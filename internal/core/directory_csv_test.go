package core

import (
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestDirectoryEntriesAndCSVExport(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	put(t, filepath.Join(root, "A", "same", "child.bin"), strings.Repeat("x", 1024))
	put(t, filepath.Join(root, "A", "own.bin"), strings.Repeat("x", 512))
	put(t, filepath.Join(root, "A", "zero.bin"), "")
	put(t, filepath.Join(root, "A", ".secret"), strings.Repeat("x", 512))
	put(t, filepath.Join(root, "A", ".private", "hidden.bin"), strings.Repeat("x", 512))
	put(t, filepath.Join(root, "B", "same", "child.txt"), "ok")
	put(t, filepath.Join(root, ".hidden", "child.txt"), "hidden")
	put(t, filepath.Join(root, "root-file.txt"), "root file")
	put(t, filepath.Join(root, "root-zero.txt"), "")
	if err := os.Mkdir(filepath.Join(root, "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(root, "cycle")); err != nil {
		t.Logf("platform does not allow test symlinks: %v", err)
	} else if err := os.Symlink(filepath.Join(root, "root-file.txt"), filepath.Join(root, "A", "file-link")); err != nil {
		t.Fatal(err)
	}
	want := []DirectoryEntry{
		{Name: "A", Relative: "A", Size: "1.5 KB"},
		{Name: "own.bin", Relative: "A/own.bin", Size: "512 B"},
		{Name: "same", Relative: "A/same", Size: "1.0 KB"},
		{Name: "child.bin", Relative: "A/same/child.bin", Size: "1.0 KB"},
		{Name: "zero.bin", Relative: "A/zero.bin", Size: "0 B"},
		{Name: "B", Relative: "B", Size: "2 B"},
		{Name: "same", Relative: "B/same", Size: "2 B"},
		{Name: "child.txt", Relative: "B/same/child.txt", Size: "2 B"},
		{Name: "empty", Relative: "empty", Size: "0 B"},
		{Name: "root-file.txt", Relative: "root-file.txt", Size: "9 B"},
		{Name: "root-zero.txt", Relative: "root-zero.txt", Size: "0 B"},
	}
	rows, err := DirectoryEntries(ctx, root, false)
	if err != nil || !reflect.DeepEqual(directoryEntryBasics(rows), want) {
		t.Fatalf("recursive rows: %+v, want %+v, error %v", rows, want, err)
	}
	for _, hidden := range []bool{false, true} {
		rows, err := DirectoryEntries(ctx, root, hidden)
		if err != nil {
			t.Fatal(err)
		}
		if hidden {
			wantHidden := append([]DirectoryEntry{
				{Name: ".hidden", Relative: ".hidden", Size: "6 B"},
				{Name: "child.txt", Relative: ".hidden/child.txt", Size: "6 B"},
				{Name: "A", Relative: "A", Size: "2.5 KB"},
				{Name: ".private", Relative: "A/.private", Size: "512 B"},
				{Name: "hidden.bin", Relative: "A/.private/hidden.bin", Size: "512 B"},
				{Name: ".secret", Relative: "A/.secret", Size: "512 B"},
			}, want[1:]...)
			if !reflect.DeepEqual(directoryEntryBasics(rows), wantHidden) {
				t.Fatalf("hidden rows/sizes incorrect: %+v, want %+v", rows, wantHidden)
			}
		}
		out := filepath.Join(t.TempDir(), "folders.csv")
		if err := WriteDirectoryCSV(ctx, root, out, hidden); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil || !strings.HasPrefix(string(data), "\ufeff") {
			t.Fatalf("UTF-8 BOM missing: %q, error %v", data, err)
		}
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
		if err != nil || len(records) != len(rows)+1 || !reflect.DeepEqual(records[0], []string{"名称", "相对路径", "大小"}) {
			t.Fatalf("CSV header/row count incorrect: %+v, error %v", records, err)
		}
		for i, row := range rows {
			if !reflect.DeepEqual(records[i+1], []string{row.Name, row.Relative, row.Size}) {
				t.Fatalf("CSV differs from preview: %+v, %+v", records[i+1], row)
			}
		}
		if err := WriteDirectoryCSV(ctx, root, out, !hidden); err == nil {
			t.Fatal("existing file overwritten")
		}
		if after, _ := os.ReadFile(out); string(after) != string(data) {
			t.Fatal("failed export changed existing file")
		}
	}
	for bytes, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 2304: "2.3 KB", 10 * 1024: "10 KB", 1024 * 1024: "1.0 MB", 1024 * 1024 * 1024: "1.0 GB", 1024 * 1024 * 1024 * 1024: "1.0 TB"} {
		if got := directorySizeText(bytes); got != want {
			t.Fatalf("size %d: %q, want %q", bytes, got, want)
		}
	}
}

func TestDirectoryCSVEmptySpecialNamesAndFailures(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "folders.csv")
	rows, err := DirectoryEntries(ctx, root, false)
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty preview must be an empty array: %+v %v", rows, err)
	}
	if err := WriteDirectoryCSV(ctx, root, out, false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(out); string(data) != "\ufeff名称,相对路径,大小\n" {
		t.Fatalf("empty CSV should contain only header: %q", data)
	}
	names := []string{"中文,目录", "=原始名称"}
	fileName := "child,说明.txt"
	if runtime.GOOS != "windows" {
		names = append(names, "带\"引号", "带\n换行")
	}
	for _, name := range names {
		put(t, filepath.Join(root, name, fileName), "x")
	}
	out = filepath.Join(t.TempDir(), "quoted.csv")
	if err := WriteDirectoryCSV(ctx, root, out, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
	if err != nil || len(records) != 2*len(names)+1 {
		t.Fatalf("special names did not round-trip: %+v %v", records, err)
	}
	seen := map[string]bool{}
	for _, row := range records[1:] {
		if row[0] != filepath.Base(filepath.FromSlash(row[1])) || row[2] != "1 B" {
			t.Fatalf("special name changed: %+v", row)
		}
		seen[row[1]] = true
	}
	for _, name := range names {
		if !seen[name] || !seen[name+"/"+fileName] {
			t.Fatalf("name missing: %q", name)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, source := range []string{root, filepath.Join(root, "missing"), filepath.Join(root, names[0], fileName)} {
		out := filepath.Join(t.TempDir(), "failed.csv")
		if err := WriteDirectoryCSV(cancelled, source, out, true); err == nil {
			t.Fatal("invalid/cancelled export succeeded")
		}
		if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed export left output: %v", err)
		}
		if source != root {
			if rows, err := DirectoryEntries(ctx, source, true); err == nil || rows != nil {
				t.Fatalf("invalid source returned partial rows: %+v %v", rows, err)
			}
		}
	}
	link := filepath.Join(t.TempDir(), "linked.csv")
	if err := os.Symlink(out, link); err == nil {
		if err := WriteDirectoryCSV(ctx, root, link, false); err == nil {
			t.Fatal("symlink destination accepted")
		}
		if after, _ := os.ReadFile(out); string(after) != string(data) {
			t.Fatal("symlink target changed")
		}
	}
	missingTarget := filepath.Join(t.TempDir(), "missing.csv")
	if err := os.Symlink(missingTarget, filepath.Join(root, "dangling.csv")); err == nil {
		for _, write := range []func(context.Context, string, string, bool, ...DirectoryExportOptions) error{WriteDirectoryCSV, WriteDirectoryText} {
			if err := write(ctx, root, filepath.Join(root, "dangling.csv"), false); err == nil {
				t.Fatal("dangling symlink destination accepted")
			}
			if _, err := os.Lstat(missingTarget); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("dangling symlink target was created: %v", err)
			}
		}
	}
	missing := filepath.Join(t.TempDir(), "missing", "folders.csv")
	if err := WriteDirectoryCSV(ctx, root, missing, false); err == nil {
		t.Fatal("missing destination parent accepted")
	}
	if _, err := os.Lstat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed write left output: %v", err)
	}
}
