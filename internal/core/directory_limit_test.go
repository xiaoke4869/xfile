package core

import (
	"context"
	"encoding/csv"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// This reader fails on any enumeration or directory open after the final item.
type directoryExportProbe struct {
	fs.ReadDirFile
	t      *testing.T
	seen   *int
	closed *int
}

func (p *directoryExportProbe) ReadDir(n int) ([]fs.DirEntry, error) {
	p.t.Helper()
	if n != 1 || *p.seen >= directoryExportLimit {
		p.t.Fatalf("read after limit or unbounded read: n=%d seen=%d", n, *p.seen)
	}
	entries, err := p.ReadDirFile.ReadDir(n)
	*p.seen += len(entries)
	return entries, err
}

func (p *directoryExportProbe) Close() error {
	*p.closed++
	return p.ReadDirFile.Close()
}

func TestDirectoryExportStopsReadingAtLimit(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, shape := range []string{"below", "exact", "over", "nested", "final-directory"} {
			t.Run(fmt.Sprintf("table=%v/%s", table, shape), func(t *testing.T) {
				files := fstest.MapFS{}
				n := directoryExportLimit
				switch shape {
				case "below":
					n--
				case "over":
					n++
				case "nested":
					files["a-complete/file.txt"] = &fstest.MapFile{Data: []byte("ok")}
				case "final-directory":
					n--
					files["z-folder/never-read.txt"] = &fstest.MapFile{}
				}
				for i := 0; i < n; i++ {
					name := fmt.Sprintf("a%05d.txt", i)
					if shape == "nested" {
						name = "b-partial/" + name
					}
					files[name] = &fstest.MapFile{Data: []byte("x")}
				}
				seen, opened, closed := 0, 0, 0
				root, count, _, err := scanDirectoryExportTree(context.Background(), false, table, func(path string) (fs.ReadDirFile, error) {
					if seen >= directoryExportLimit {
						t.Fatalf("opened %q after limit", path)
					}
					file, err := files.Open(path)
					if err != nil {
						return nil, err
					}
					opened++
					return &directoryExportProbe{ReadDirFile: file.(fs.ReadDirFile), t: t, seen: &seen, closed: &closed}, nil
				})
				want := directoryExportLimit
				if shape == "below" {
					want--
				}
				if err != nil || count != want || seen != want || opened != closed {
					t.Fatalf("count=%d seen=%d opened=%d closed=%d error=%v", count, seen, opened, closed, err)
				}
				if root.complete != (shape == "below") {
					t.Fatalf("root completion incorrect: %v", root.complete)
				}
				if shape == "nested" {
					complete, partial := root.children[0], root.children[1]
					if !complete.complete || complete.bytes != 2 || partial.complete || len(partial.children) != directoryExportLimit-3 {
						t.Fatalf("subtree completion/sizes incorrect: %+v %+v", complete, partial)
					}
				}
				if shape == "final-directory" && (opened != 1 || root.children[len(root.children)-1].complete) {
					t.Fatal("final directory was scanned")
				}
			})
		}
	}
}

func TestDirectoryExportLimitPreviewAndFiles(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	for i := 0; i < directoryExportLimit; i++ {
		put(t, filepath.Join(root, "items", fmt.Sprintf("file%05d.txt", i)), "x")
	}
	rows, err := DirectoryEntries(ctx, root, false)
	if err != nil || len(rows) != directoryExportLimit {
		t.Fatalf("CSV preview count %d: %v", len(rows), err)
	}
	if rows[0].Relative != "items" || rows[0].Size != "未完整统计" {
		t.Fatalf("partial folder reported a complete size: %+v", rows[0])
	}
	for _, row := range rows[1:] {
		if row.Size != "1 B" {
			t.Fatalf("file size changed: %+v", row)
		}
	}
	text, err := DirectoryText(ctx, root, false)
	if err != nil || !strings.HasSuffix(text, "\n\n"+directoryExportLimitNotice+"\n") {
		t.Fatalf("TXT limit notice missing: %v", err)
	}
	entries := strings.TrimSuffix(strings.TrimPrefix(text, ".\n"), "\n"+directoryExportLimitNotice+"\n")
	if strings.Count(entries, "\n") != directoryExportLimit {
		t.Fatalf("TXT result count %d", strings.Count(entries, "\n"))
	}
	txtPath := filepath.Join(t.TempDir(), "structure.txt")
	if err := WriteDirectoryText(ctx, root, txtPath, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(txtPath); err != nil || string(data) != text {
		t.Fatalf("saved TXT differs from preview: %v", err)
	}
	csvPath := filepath.Join(t.TempDir(), "structure.csv")
	if err := WriteDirectoryCSV(ctx, root, csvPath, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
	if err != nil || len(records) != directoryExportLimit+1 {
		t.Fatalf("saved CSV count %d: %v", len(records), err)
	}
	for i, row := range rows {
		if !reflect.DeepEqual(records[i+1], []string{row.Name, row.Relative, row.Size}) {
			t.Fatalf("saved CSV differs at %d: %+v %+v", i, records[i+1], row)
		}
	}
}
