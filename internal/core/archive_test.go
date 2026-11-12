package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchiveScanBudgetAndNoPartialPlan(t *testing.T) {
	c := archiveFixture(t)
	c.Target = filepath.Join(filepath.Dir(c.Source), "existing")
	if err := os.Mkdir(c.Target, 0755); err != nil {
		t.Fatal(err)
	}
	archiveWrite(t, filepath.Join(c.Source, "keep.txt"), "keep")
	// Hidden empty directories must count too; a file-only limit misses this case.
	for i := 0; i < ArchiveScanLimit/2; i++ {
		if i > 0 {
			if err := os.Mkdir(filepath.Join(c.Source, fmt.Sprintf(".hidden-%05d", i)), 0755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Mkdir(filepath.Join(c.Target, fmt.Sprintf("empty-%05d", i)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	p := archivePlan(t, c)
	if len(p.Files) != 1 || len(p.Existing) != 5000 || len(p.Excluded) != 4999 {
		t.Fatalf("wrong boundary counts: %d %d %d", len(p.Files), len(p.Existing), len(p.Excluded))
	}
	if p.ID != archivePlan(t, c).ID {
		t.Fatal("bounded scan changed plan ordering")
	}
	archiveWrite(t, filepath.Join(c.Target, "extra"), "existing")
	p, err := BuildArchivePlan(context.Background(), c)
	if err == nil || !strings.Contains(err.Error(), "10000") || p.ID != "" || len(p.Files) != 0 || len(p.Existing) != 0 {
		t.Fatalf("partial plan returned: %+v %v", p, err)
	}
	if b, err := os.ReadFile(filepath.Join(c.Source, "keep.txt")); err != nil || string(b) != "keep" {
		t.Fatal("over-limit preview modified source", err)
	}
	if b, err := os.ReadFile(filepath.Join(c.Target, "extra")); err != nil || string(b) != "existing" {
		t.Fatal("over-limit preview modified target", err)
	}
}

func TestArchiveScanCancellationAndDeadline(t *testing.T) {
	c := archiveFixture(t)
	archiveWrite(t, filepath.Join(c.Source, "a.txt"), "keep")
	for _, deadline := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		want := context.Canceled
		if deadline {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			want = context.DeadlineExceeded
		} else {
			cancel()
		}
		p, err := BuildArchivePlan(ctx, c)
		cancel()
		if !errors.Is(err, want) || p.ID != "" || len(p.Files) > 0 {
			t.Fatalf("%+v %v", p, err)
		}
		if deadline && !strings.Contains(err.Error(), "30 秒") {
			t.Fatal("missing timeout guidance", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scanner := archiveScanner{}
	visited := 0
	err := scanner.walk(ctx, c.Source, func(string, os.DirEntry) error { visited++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || visited != 1 {
		t.Fatal("active walk ignored cancellation", visited, err)
	}
}

func archiveFixture(t *testing.T) ArchiveConfig {
	t.Helper()
	root, err := Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	if err = os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	return ArchiveConfig{Source: source, Target: filepath.Join(source, "归档结果"), Recursive: true, Primary: "type", DateGranularity: "month", Duplicate: "suffix"}
}
func archiveWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func archivePlan(t *testing.T, c ArchiveConfig) ArchivePlan {
	t.Helper()
	p, err := BuildArchivePlan(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func archiveRun(t *testing.T, ctx context.Context, p ArchivePlan, update func(Task)) Task {
	t.Helper()
	root, _ := Canonical(t.TempDir())
	task := NewArchiveTask(p, root)
	if err := AtomicJSON(filepath.Join(root, "summary.json"), task); err != nil {
		t.Fatal(err)
	}
	return RunArchive(ctx, p, task, update)
}
func TestArchiveGroupingBoundaries(t *testing.T) {
	timestamp := time.Date(2026, 11, 10, 23, 59, 0, 0, time.Local).UnixNano()
	cases := []struct {
		name, dimension, granularity, want string
		bytes                              int64
	}{
		{"a.JPG", "type", "month", "图片", 0}, {"a.mp4", "type", "month", "视频", 0}, {"a.flac", "type", "month", "音频", 0},
		{"a.pdf", "type", "month", "文档", 0}, {"a.tar.gz", "type", "month", "压缩包", 0}, {"a.go", "type", "month", "其他", 0},
		{"README", "type", "month", "无扩展名", 0}, {".env", "type", "month", "无扩展名", 0}, {".ENV", "type", "month", "无扩展名", 0},
		{"a", "date", "month", "2026-11", 0}, {"a", "date", "year", "2026", 0},
		{"a", "size", "month", "小于1MiB", 0}, {"a", "size", "month", "小于1MiB", (1 << 20) - 1},
		{"a", "size", "month", "1MiB至10MiB", 1 << 20}, {"a", "size", "month", "10MiB至100MiB", 10 << 20},
		{"a", "size", "month", "100MiB至1GiB", 100 << 20}, {"a", "size", "month", "至少1GiB", 1 << 30},
	}
	for _, tt := range cases {
		if got := archiveGroup(File{Source: tt.name, Modified: timestamp, Size: tt.bytes}, tt.dimension, tt.granularity); got != tt.want {
			t.Errorf("%+v: %s", tt, got)
		}
	}
}
func TestArchivePreviewAndVerifiedMoves(t *testing.T) {
	c := archiveFixture(t)
	c.Secondary = "date"
	date := time.Date(2026, 11, 10, 12, 0, 0, 0, time.Local)
	for _, name := range []string{"a.JPG", "sub/a.JPG", "sub/b.txt", "README", ".hidden", "sub/.nested"} {
		path := filepath.Join(c.Source, name)
		archiveWrite(t, path, name)
		if err := os.Chtimes(path, date, date); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(c.Source, "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(c.Source, "a.JPG"), filepath.Join(c.Source, "link")); err != nil {
		t.Fatal(err)
	}
	p := archivePlan(t, c)
	if len(p.Files) != 4 || p.Renamed != 1 || len(p.Excluded) != 3 || len(p.Issues) > 0 {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(c.Target); !os.IsNotExist(err) {
		t.Fatal("preview wrote target")
	}
	if p.ID != archivePlan(t, c).ID {
		t.Fatal("unstable preview")
	}
	task := archiveRun(t, context.Background(), p, func(Task) {})
	if task.Status != "succeeded" || task.Moved != 4 || task.DoneBytes != p.Bytes {
		t.Fatalf("%+v", task)
	}
	for _, f := range p.Files {
		content, err := os.ReadFile(f.Target)
		rel, _ := filepath.Rel(c.Source, f.Source)
		if err != nil || string(content) != filepath.ToSlash(rel) {
			t.Fatal(f, string(content), err)
		}
		if _, err := os.Stat(f.Source); !os.IsNotExist(err) {
			t.Fatal("source remains", f.Source)
		}
	}
	if _, err := os.Stat(filepath.Join(c.Source, "empty")); err != nil {
		t.Fatal("empty directory removed")
	}
	for _, name := range []string{".hidden", "sub/.nested", "link"} {
		if _, err := os.Lstat(filepath.Join(c.Source, name)); err != nil {
			t.Fatal(err)
		}
	}
	next := archivePlan(t, c)
	if len(next.Files) != 0 {
		t.Fatal("target rescanned", next.Files)
	}
	for _, name := range []string{"summary.json", "operations.jsonl", "moves.csv", "report.md"} {
		if _, err := os.Stat(filepath.Join(task.Directory, name)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestArchiveOptionsAndConflicts(t *testing.T) {
	c := archiveFixture(t)
	archiveWrite(t, filepath.Join(c.Source, "a.txt"), "one")
	archiveWrite(t, filepath.Join(c.Source, "sub/a.txt"), "two")
	archiveWrite(t, filepath.Join(c.Source, ".hidden"), "hidden")
	archiveWrite(t, filepath.Join(c.Target, "文档/a.txt"), "existing")
	p := archivePlan(t, c)
	if len(p.Files) != 2 || p.Renamed != 2 || !strings.HasSuffix(p.Files[0].Target, "a__2.txt") || !strings.HasSuffix(p.Files[1].Target, "a__3.txt") {
		t.Fatalf("%+v", p)
	}
	c.Duplicate = "block"
	if len(archivePlan(t, c).Issues) == 0 {
		t.Fatal("block ignored")
	}
	c.Duplicate = "suffix"
	c.Recursive = false
	c.Hidden = true
	if len(archivePlan(t, c).Files) != 2 {
		t.Fatal("hidden/recursive ignored")
	}
	archiveWrite(t, filepath.Join(c.Target, "图片"), "keep")
	archiveWrite(t, filepath.Join(c.Source, "picture.png"), "image")
	if len(archivePlan(t, c).Issues) == 0 {
		t.Fatal("directory conflict allowed")
	}
	c.Secondary = c.Primary
	if _, err := BuildArchivePlan(context.Background(), c); err == nil {
		t.Fatal("duplicate dimensions allowed")
	}
	c.Secondary = ""
	c.Target = c.Source
	if _, err := BuildArchivePlan(context.Background(), c); err == nil {
		t.Fatal("same source target allowed")
	}
	c.Target = filepath.Dir(c.Source)
	if _, err := BuildArchivePlan(context.Background(), c); err == nil {
		t.Fatal("ancestor target allowed")
	}
}
func TestArchiveCancellationAndLateConflict(t *testing.T) {
	t.Run("cancel before first", func(t *testing.T) {
		c := archiveFixture(t)
		archiveWrite(t, filepath.Join(c.Source, "a.txt"), "one")
		p := archivePlan(t, c)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		task := archiveRun(t, ctx, p, func(Task) {})
		if task.Status != "cancelled" || task.Moved != 0 {
			t.Fatalf("%+v", task)
		}
		if _, err := os.Stat(c.Target); !os.IsNotExist(err) {
			t.Fatal("cancel created target")
		}
	})
	t.Run("late conflict keeps both and continues", func(t *testing.T) {
		c := archiveFixture(t)
		archiveWrite(t, filepath.Join(c.Source, "a.txt"), "one")
		archiveWrite(t, filepath.Join(c.Source, "b.txt"), "two")
		p := archivePlan(t, c)
		archiveWrite(t, p.Files[0].Target, "external")
		task := archiveRun(t, context.Background(), p, func(Task) {})
		if task.Moved != 1 || task.Items[0].Error == "" || task.Items[1].Error != "" {
			t.Fatalf("%+v", task)
		}
		if b, _ := os.ReadFile(p.Files[0].Target); string(b) != "external" {
			t.Fatal("overwritten")
		}
		if b, _ := os.ReadFile(p.Files[0].Source); string(b) != "one" {
			t.Fatal("source removed")
		}
		if _, err := os.Stat(strings.TrimSuffix(p.Files[0].Target, ".txt") + "__2.txt"); !os.IsNotExist(err) {
			t.Fatal("late conflict silently renamed")
		}
	})
	t.Run("cancel after first", func(t *testing.T) {
		c := archiveFixture(t)
		archiveWrite(t, filepath.Join(c.Source, "a.txt"), "one")
		archiveWrite(t, filepath.Join(c.Source, "b.txt"), "two")
		p := archivePlan(t, c)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		task := archiveRun(t, ctx, p, func(task Task) {
			if task.Moved == 1 {
				cancel()
			}
		})
		if task.Status != "cancelled" || task.Moved != 1 {
			t.Fatalf("%+v", task)
		}
		if _, err := os.Stat(p.Files[0].Target); err != nil {
			t.Fatal("successful item rolled back")
		}
		if _, err := os.Stat(p.Files[1].Source); err != nil {
			t.Fatal("cancelled source removed")
		}
	})
	t.Run("changed source", func(t *testing.T) {
		c := archiveFixture(t)
		archiveWrite(t, filepath.Join(c.Source, "a.txt"), "one")
		p := archivePlan(t, c)
		archiveWrite(t, p.Files[0].Source, "modified source")
		task := archiveRun(t, context.Background(), p, func(Task) {})
		if task.Moved != 0 || task.Items[0].Error == "" {
			t.Fatalf("%+v", task)
		}
	})
}
