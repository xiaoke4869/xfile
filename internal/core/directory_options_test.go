package core

import (
	"context"
	"encoding/csv"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Old fixtures still check the original fields, while metadata is checked below.
func directoryEntryBasics(rows []DirectoryEntry) []DirectoryEntry {
	result := make([]DirectoryEntry, len(rows))
	for i, row := range rows {
		result[i] = DirectoryEntry{Name: row.Name, Relative: row.Relative, Size: row.Size}
	}
	return result
}

func TestDirectoryExportCustomColumnsAndMetadata(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	put(t, filepath.Join(root, "images", "cover.JPG"), "image")
	put(t, filepath.Join(root, "README"), "read me")
	put(t, filepath.Join(root, ".env"), "secret")
	put(t, filepath.Join(root, "zero.txt"), "")
	modified := time.Date(2026, 12, 8, 12, 34, 56, 0, time.Local)
	photo := filepath.Join(root, "images", "cover.JPG")
	if err := os.Chtimes(photo, modified, modified); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, column := range directoryColumns {
		ids = append(ids, column.id)
	}
	options := DirectoryExportOptions{Recursive: true, Columns: ids}
	preview, err := PreviewDirectory(ctx, root, false, true, options)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := Canonical(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]DirectoryEntry{}
	for _, row := range preview.Entries {
		seen[row.Relative] = row
		if row.Absolute != filepath.Join(canonical, filepath.FromSlash(row.Relative)) {
			t.Fatalf("absolute path: %+v", row)
		}
		info, err := os.Stat(row.Absolute)
		if err != nil {
			t.Fatal(err)
		}
		if row.Modified != directoryTime(info.ModTime()) || row.Created != directoryTime(directoryCreatedTime(info)) {
			t.Fatalf("wrong timestamps: %+v", row)
		}
		if (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && row.Created == "" {
			t.Fatalf("native creation time missing: %+v", row)
		}
	}
	image := seen["images/cover.JPG"]
	if image.Type != "文件" || image.Extension != "jpg" || image.Bytes != "5" || image.Depth != 2 || image.Parent != "images" || image.Modified != "2026-12-08 12:34:56" {
		t.Fatalf("image metadata: %+v", image)
	}
	folder := seen["images"]
	if folder.Type != "文件夹" || folder.Extension != "" || folder.Size != "5 B" || folder.Bytes != "5" || folder.Depth != 1 || folder.Parent != "" {
		t.Fatalf("folder metadata: %+v", folder)
	}
	if seen["README"].Extension != "" || seen["zero.txt"].Bytes != "0" {
		t.Fatal("extension or zero bytes incorrect")
	}
	if _, ok := seen[".env"]; ok {
		t.Fatal("hidden file included")
	}
	hidden, err := DirectoryEntries(ctx, root, true, options)
	if err != nil || hidden[0].Name != ".env" || hidden[0].Extension != "" {
		t.Fatalf("dot file extension: %+v %v", hidden, err)
	}
	fakeInfo, _ := (fstest.MapFS{"file": {ModTime: modified}}).Stat("file")
	if directoryTime(time.Time{}) != "" || !directoryCreatedTime(fakeInfo).IsZero() {
		t.Fatal("unavailable timestamps were invented")
	}
	out := filepath.Join(t.TempDir(), "all.csv")
	if err := WriteDirectoryCSV(ctx, root, out, false, options); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || !strings.HasPrefix(string(data), "\ufeff") {
		t.Fatalf("BOM/read: %v", err)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
	if err != nil || len(records) != len(preview.Entries)+1 || len(records[0]) != 11 {
		t.Fatalf("CSV shape: %+v %v", records, err)
	}
	for i, row := range preview.Entries {
		for j, id := range ids {
			if records[i+1][j] != row.column(id) {
				t.Fatalf("CSV/preview mismatch: %s %q != %q", id, records[i+1][j], row.column(id))
			}
		}
	}
	options.Columns = []string{"modified", "type", "name"}
	out = filepath.Join(t.TempDir(), "subset.csv")
	if err := WriteDirectoryCSV(ctx, root, out, false, options); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(out)
	records, err = csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
	if err != nil || !reflect.DeepEqual(records[0], []string{"名称", "类型", "修改时间"}) {
		t.Fatalf("fixed column order: %v %v", records, err)
	}
	for _, columns := range [][]string{{}, {"unknown"}, {"name", "name"}} {
		options.Columns = columns
		out = filepath.Join(t.TempDir(), "invalid.csv")
		if err := WriteDirectoryCSV(ctx, root, out, false, options); err == nil {
			t.Fatalf("invalid columns accepted: %v", columns)
		}
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Fatalf("invalid export left output: %v", err)
		}
	}
	ids, err = (DirectoryExportOptions{}).ColumnIDs()
	if err != nil || len(ids) != 7 {
		t.Fatalf("default columns: %v %v", ids, err)
	}
}

func TestDirectoryExportCurrentLevelNeverOpensChildren(t *testing.T) {
	ctx := context.Background()
	files := fstest.MapFS{"folder/nested/deep.txt": {Data: []byte("secret")}, "root.txt": {Data: []byte("root")}, ".hidden/secret.txt": {Data: []byte("hidden")}}
	options := DirectoryExportOptions{Recursive: false}
	for _, table := range []bool{false, true} {
		root, count, skipped, err := scanDirectoryExportTree(ctx, false, table, func(path string) (fs.ReadDirFile, error) {
			if path != "." {
				t.Fatalf("current-level export opened child directory: %s", path)
			}
			file, err := files.Open(path)
			if err != nil {
				return nil, err
			}
			return file.(fs.ReadDirFile), nil
		}, options)
		if err != nil || count != 2 || len(skipped) != 0 {
			t.Fatalf("current level scan: %d %v %v", count, skipped, err)
		}
		rows := directoryEntries(root)
		if rows[0].Size != "未统计" || rows[0].Bytes != "" || rows[1].Bytes != "4" || strings.Contains(directoryText(root, count), "deep.txt") {
			t.Fatalf("current level data: %+v", rows)
		}
	}
	root := t.TempDir()
	put(t, filepath.Join(root, "folder", "child.txt"), "child")
	put(t, filepath.Join(root, "root.txt"), "root")
	preview, err := PreviewDirectory(ctx, root, false, true, options)
	if err != nil || len(preview.Entries) != 2 || preview.Entries[0].Size != "未统计" {
		t.Fatalf("current-level preview: %+v %v", preview, err)
	}
	for _, table := range []bool{false, true} {
		out := filepath.Join(t.TempDir(), "structure")
		write := WriteDirectoryText
		if table {
			write = WriteDirectoryCSV
		}
		if err := write(ctx, root, out, false, options); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(out)
		if strings.Contains(string(data), "child.txt") || !strings.Contains(string(data), "root.txt") {
			t.Fatalf("current-level export recurses: %s", data)
		}
	}
}
