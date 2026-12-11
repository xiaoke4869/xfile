package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDirectoryCount(t *testing.T) {
	root := t.TempDir()
	count, err := CountDirectory(context.Background(), root, nil)
	if err != nil || count != (DirectoryCount{}) {
		t.Fatalf("empty directory: %+v %v", count, err)
	}
	put(t, filepath.Join(root, "nested", "deeper", "file.txt"), "file")
	put(t, filepath.Join(root, ".hidden"), "hidden")
	want := DirectoryCount{Folders: 2, Files: 2, Bytes: 10}
	if err := os.Symlink(root, filepath.Join(root, "cycle")); err == nil {
		want.Files++
	}
	if err := os.Symlink(filepath.Join(root, ".hidden"), filepath.Join(root, "file-link")); err == nil {
		want.Files++
	}
	var updates []DirectoryCount
	count, err = CountDirectory(context.Background(), root, func(c DirectoryCount) { updates = append(updates, c) })
	if err != nil || count != want || len(updates) == 0 {
		t.Fatalf("recursive count: %+v, updates: %+v, error: %v", count, updates, err)
	}
	previous := DirectoryCount{}
	for _, c := range updates {
		if c.Files < previous.Files || c.Folders < previous.Folders || c.Bytes < previous.Bytes || c == previous {
			t.Fatalf("non-incremental progress: %+v", updates)
		}
		previous = c
	}
	if previous != want {
		t.Fatalf("last progress: %+v, want %+v", previous, want)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = CountDirectory(ctx, root, func(DirectoryCount) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	for _, path := range []string{"", filepath.Join(root, "missing"), filepath.Join(root, ".hidden")} {
		if _, err := CountDirectory(context.Background(), path, nil); err == nil {
			t.Fatalf("invalid directory accepted: %q", path)
		}
	}
}

func TestDirectoryCountTree(t *testing.T) {
	root := t.TempDir()
	good, deep, empty, denied := filepath.Join(root, "good"), filepath.Join(root, "good", "deep"), filepath.Join(root, "empty"), filepath.Join(root, "denied")
	put(t, filepath.Join(deep, "file"), "12345")
	put(t, filepath.Join(good, ".hidden"), "123")
	for _, path := range []string{empty, denied} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(denied, "secret"), "private")
	link := filepath.Join(root, "link")
	linked := os.Symlink(good, link) == nil
	targets := []string{good, deep, empty, denied, link, filepath.Join(root, "missing"), root + "-other"}
	total, results, err := CountDirectoryTree(context.Background(), root, targets, nil)
	if err != nil || total.Bytes != 15 || results[good].Bytes != 8 || results[deep].Bytes != 5 || results[empty].Error != "" || results[empty].Bytes != 0 {
		t.Fatalf("tree: %+v %+v %v", total, results, err)
	}
	for _, target := range []string{link, filepath.Join(root, "missing"), root + "-other"} {
		if results[target].Error == "" {
			t.Fatalf("invalid target completed: %s %+v", target, results)
		}
	}
	// A root alias is allowed, but descendant links must never alias real directory results.
	if linked {
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		_, aliased, err := CountDirectoryTree(context.Background(), alias, []string{filepath.Join(alias, "good")}, nil)
		if err != nil || aliased[filepath.Join(alias, "good")].Bytes != 8 {
			t.Fatalf("alias: %+v %v", aliased, err)
		}
	}
	if err := os.Chmod(denied, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(denied, 0700)
	if _, err := os.ReadDir(denied); err == nil {
		t.Log("permission check unavailable for this user")
		return
	}
	total, results, err = CountDirectoryTree(context.Background(), root, targets, nil)
	if err == nil || results[denied].Error == "" || results[good].Error != "" || results[deep].Error != "" || results[good].Bytes != 8 || total.Bytes != 8 {
		t.Fatalf("partial failure: %+v %+v %v", total, results, err)
	}
}

func TestDirectoryCountSharedBudgetCancellation(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "child", "file"), "data")
	scanner := directoryCounter{workers: 4, slots: make(chan struct{}, 2)}
	// Occupy the shared budget: both requests must cancel without reading any entries.
	scanner.slots <- struct{}{}
	scanner.slots <- struct{}{}
	var group sync.WaitGroup
	for i := 0; i < 2; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			count, _, err := scanner.count(ctx, root, nil, func(DirectoryCount) { t.Error("read exceeded shared budget") })
			if !errors.Is(err, context.DeadlineExceeded) || count != (DirectoryCount{}) {
				t.Errorf("budget cancellation: %+v %v", count, err)
			}
		}()
	}
	group.Wait()
	if len(scanner.slots) != 2 {
		t.Fatal("scan released another request's slot")
	}
	<-scanner.slots
	<-scanner.slots
	count, _, err := scanner.count(context.Background(), root, nil, nil)
	if err != nil || count.Bytes != 4 || len(scanner.slots) != 0 {
		t.Fatalf("budget not reusable: %+v %v", count, err)
	}
}

func TestDirectoryCountQueuedLinkReplacement(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	put(t, filepath.Join(child, "file"), "data")
	outside := t.TempDir()
	put(t, filepath.Join(outside, "outside"), "not counted")
	if err := os.Symlink(outside, filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skipf("platform cannot create directory symlinks: %v", err)
	}
	scanner := directoryCounter{workers: 1, slots: make(chan struct{}, 1)}
	replaced := false
	count, _, err := scanner.count(context.Background(), root, nil, func(DirectoryCount) {
		if replaced {
			return
		}
		replaced = true
		if e := os.RemoveAll(child); e != nil {
			t.Fatal(e)
		}
		if e := os.Symlink(outside, child); e != nil {
			t.Fatal(e)
		}
	})
	if err == nil || count.Bytes != 0 {
		t.Fatalf("queued link traversed: %+v %v", count, err)
	}
}

func TestDirectoryCountBatches(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 300; i++ {
		dir := filepath.Join(root, fmt.Sprintf("dir-%03d", i))
		put(t, filepath.Join(dir, "file"), "data")
	}
	for i := 0; i < 513; i++ {
		put(t, filepath.Join(root, fmt.Sprintf("file-%03d", i)), "xx")
	}
	want := DirectoryCount{Folders: 300, Files: 813, Bytes: 2226}
	previous := DirectoryCount{}
	count, err := CountDirectory(context.Background(), root, func(current DirectoryCount) {
		if current.Bytes < previous.Bytes || current.Files < previous.Files || current.Folders < previous.Folders {
			t.Errorf("progress decreased: %+v -> %+v", previous, current)
		}
		previous = current
	})
	if err != nil || count != want || previous != want {
		t.Fatalf("multi-batch scan: %+v %+v %v", count, previous, err)
	}
}

func BenchmarkDirectoryCount(b *testing.B) {
	for _, layout := range []string{"nested", "flat"} {
		b.Run(layout, func(b *testing.B) {
			root := b.TempDir()
			for i := 0; i < 8192; i++ {
				dir := root
				if layout == "nested" {
					dir = filepath.Join(root, fmt.Sprintf("dir-%03d", i/128))
				}
				if err := os.MkdirAll(dir, 0700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%05d", i)), []byte("12345678"), 0600); err != nil {
					b.Fatal(err)
				}
			}
			b.Run("WalkDir", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					var bytes int64
					err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
						if err != nil {
							return err
						}
						if entry.IsDir() {
							return nil
						}
						info, err := entry.Info()
						if err == nil && info.Mode().IsRegular() {
							bytes += info.Size()
						}
						return err
					})
					if err != nil || bytes != 65536 {
						b.Fatalf("baseline: %d %v", bytes, err)
					}
				}
			})
			for _, workers := range []int{1, 2, 4, 8} {
				b.Run(fmt.Sprintf("workers-%d", workers), func(b *testing.B) {
					scanner := directoryCounter{workers: workers, slots: make(chan struct{}, workers)}
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						count, _, err := scanner.count(context.Background(), root, nil, nil)
						if err != nil || count.Bytes != 65536 || count.Files != 8192 {
							b.Fatalf("count: %+v %v", count, err)
						}
					}
				})
			}
		})
	}
}
