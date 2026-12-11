package core

import (
	"context"
	"encoding/csv"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
)

type permissionDirectoryReader struct {
	fs.ReadDirFile
	reads int
	err   error
}

func (r *permissionDirectoryReader) ReadDir(n int) ([]fs.DirEntry, error) {
	if r.reads > 0 {
		return nil, r.err
	}
	r.reads++
	return r.ReadDirFile.ReadDir(n)
}

func TestDirectoryExportSkipsPermissionErrors(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, denied := range []error{syscall.EACCES, syscall.EPERM} {
			files := fstest.MapFS{
				"parent/blocked/secret.txt":   {Data: []byte("secret")},
				"parent/partial/a-kept.txt":   {Data: []byte("ok")},
				"parent/partial/z-unread.txt": {Data: []byte("secret")},
				"parent/visible.txt":          {Data: []byte("ok")},
				"readable/file.txt":           {Data: []byte("yes")},
				".hidden/secret.txt":          {Data: []byte("hidden")},
			}
			root, count, skipped, err := scanDirectoryExportTree(context.Background(), false, table, func(path string) (fs.ReadDirFile, error) {
				if strings.HasPrefix(path, ".hidden") {
					t.Fatal("filtered hidden directory opened")
				}
				if path == "parent/blocked" {
					return nil, &os.PathError{Op: "open", Path: path, Err: denied}
				}
				f, e := files.Open(path)
				if e != nil {
					return nil, e
				}
				if path == "parent/partial" {
					return &permissionDirectoryReader{ReadDirFile: f.(fs.ReadDirFile), err: &os.PathError{Op: "readdir", Path: path, Err: denied}}, nil
				}
				return f.(fs.ReadDirFile), nil
			})
			if err != nil || count != 7 || !reflect.DeepEqual(skipped, []string{"parent/blocked", "parent/partial"}) {
				t.Fatalf("table=%v denied=%v count=%d skipped=%v err=%v", table, denied, count, skipped, err)
			}
			rows := directoryEntries(root)
			want := []DirectoryEntry{
				{Name: "parent", Relative: "parent", Size: "未完整统计"},
				{Name: "blocked", Relative: "parent/blocked", Size: "未完整统计"},
				{Name: "partial", Relative: "parent/partial", Size: "未完整统计"},
				{Name: "a-kept.txt", Relative: "parent/partial/a-kept.txt", Size: "2 B"},
				{Name: "visible.txt", Relative: "parent/visible.txt", Size: "2 B"},
				{Name: "readable", Relative: "readable", Size: "3 B"},
				{Name: "file.txt", Relative: "readable/file.txt", Size: "3 B"},
			}
			if root.complete || !reflect.DeepEqual(directoryEntryBasics(rows), want) {
				t.Fatalf("partial sizes/results incorrect: %+v", rows)
			}
			text := directoryText(root, count)
			if !strings.Contains(text, "file.txt") || !strings.Contains(text, "blocked") || strings.Contains(text, "secret.txt") || strings.Contains(text, "z-unread.txt") {
				t.Fatalf("TXT did not preserve readable siblings: %s", text)
			}
		}
	}
	for _, fault := range []error{syscall.EACCES, syscall.EPERM, fs.ErrNotExist, context.Canceled} {
		root, _, _, err := scanDirectoryExportTree(context.Background(), false, false, func(string) (fs.ReadDirFile, error) { return nil, fault })
		if !errors.Is(err, fault) || root != nil {
			t.Fatalf("root failure swallowed: %v", err)
		}
	}
	files := fstest.MapFS{"child/file.txt": {}}
	for _, fault := range []error{fs.ErrNotExist, context.Canceled} {
		root, _, _, err := scanDirectoryExportTree(context.Background(), false, false, func(path string) (fs.ReadDirFile, error) {
			if path == "child" {
				return nil, fault
			}
			f, e := files.Open(path)
			if e != nil {
				return nil, e
			}
			return f.(fs.ReadDirFile), nil
		})
		if !errors.Is(err, fault) || root != nil {
			t.Fatalf("non-permission failure swallowed: %v", err)
		}
	}
}

func TestDirectoryPermissionPreviewAndExport(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	put(t, filepath.Join(source, "parent", "blocked", "secret.txt"), "secret")
	put(t, filepath.Join(source, "parent", "visible.txt"), "ok")
	put(t, filepath.Join(source, "readable.txt"), "yes")
	blocked := filepath.Join(source, "parent", "blocked")
	canonicalBlocked, err := Canonical(blocked)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(blocked, 0755)
	if f, err := os.Open(blocked); err == nil {
		f.Close()
		t.Skip("directory permissions are not enforced on this platform/user")
	}
	for _, table := range []bool{false, true} {
		preview, err := PreviewDirectory(ctx, source, false, table)
		if err != nil || !reflect.DeepEqual(preview.SkippedDirectories, []string{canonicalBlocked}) || preview.Limited {
			t.Fatalf("permission preview: %+v %v", preview, err)
		}
		destination := filepath.Join(t.TempDir(), "structure.txt")
		if table {
			destination = filepath.Join(t.TempDir(), "structure.csv")
			if err := WriteDirectoryCSV(ctx, source, destination, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(destination)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
			if err != nil || len(rows) != len(preview.Entries)+1 {
				t.Fatalf("partial CSV: %v %v", rows, err)
			}
			for i, entry := range preview.Entries {
				if !reflect.DeepEqual(rows[i+1], []string{entry.Name, entry.Relative, entry.Size}) {
					t.Fatalf("CSV differs from preview: %v %+v", rows[i+1], entry)
				}
			}
		} else {
			if err := WriteDirectoryText(ctx, source, destination, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(destination)
			if err != nil || string(data) != preview.Text {
				t.Fatalf("partial TXT differs: %v", err)
			}
		}
	}
	if err := os.Chmod(blocked, 0755); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewDirectory(ctx, source, false, true)
	if err != nil || len(preview.SkippedDirectories) != 0 || preview.Entries[0].Size != "8 B" {
		t.Fatalf("restored permissions retained incomplete result: %+v %v", preview, err)
	}
	if err := os.Chmod(source, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(source, 0755)
	for _, table := range []bool{false, true} {
		if _, err := PreviewDirectory(ctx, source, false, table); !os.IsPermission(err) {
			t.Fatalf("unreadable root accepted: %v", err)
		}
	}
}
