package search

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestIndexedFilesFollowCommittedListingChanges(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "files")
	for _, name := range []string{"stable.txt", "modified.txt", "rename.txt", "deleted.txt"} {
		writeTestFile(t, filepath.Join(rootPath, name))
	}
	s, _, err := openIndexStore(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := testStoreRoot(t, s, rootPath)
	baseline, err := storedScan(t, s, root, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(rootPath, "rename.txt"), filepath.Join(rootPath, "renamed.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(rootPath, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"new.txt", "newdir/child.txt", "skip/hidden.txt"} {
		writeTestFile(t, filepath.Join(rootPath, name))
	}
	if err := os.Symlink(filepath.Join(rootPath, "stable.txt"), filepath.Join(rootPath, "link.txt")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	complete, err := s.preparePass(ctx, root, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	control := &scanControl{store: s, rootID: root.ID, complete: complete,
		changedFiles: map[string]bool{filepath.Join(rootPath, "modified.txt"): true, filepath.Join(rootPath, "deleted.txt"): true},
		skip:         func(path string) bool { return within(filepath.Join(rootPath, "skip"), path) },
	}
	result, err := scan(context.WithValue(ctx, scanControlKey{}, control), rootPath, baseline.Tree, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(control.indexedFiles)
	want := []string{filepath.Join(rootPath, "modified.txt"), filepath.Join(rootPath, "new.txt"), filepath.Join(rootPath, "newdir", "child.txt"), filepath.Join(rootPath, "renamed.txt")}
	sort.Strings(want)
	if !reflect.DeepEqual(control.indexedFiles, want) {
		t.Fatalf("unchanged/deleted/skipped/directory entries leaked or changed files missing: %v", control.indexedFiles)
	}
	// Calibration uses no collector and never floods the task center.
	complete, err = s.preparePass(ctx, root, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	calibration := &scanControl{store: s, rootID: root.ID, complete: complete}
	if _, err = scan(context.WithValue(ctx, scanControlKey{}, calibration), rootPath, result.Tree, nil, "", nil); err != nil {
		t.Fatal(err)
	}
	if len(calibration.indexedFiles) != 0 {
		t.Fatal("calibration created file update records")
	}
	// A failed/cancelled listing cannot report its partially read files.
	complete, err = s.preparePass(ctx, root, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	cancelledCtx, cancel := context.WithCancel(ctx)
	failed := &scanControl{store: s, rootID: root.ID, complete: complete, changedFiles: map[string]bool{}}
	failed.begin = func(string) (context.Context, func(int, int), func()) {
		return cancelledCtx, func(int, int) { cancel() }, func() {}
	}
	if _, err = scan(context.WithValue(ctx, scanControlKey{}, failed), rootPath, nil, nil, "", nil); err == nil || len(failed.indexedFiles) != 0 {
		t.Fatalf("failed listing reported successful updates: %v, %v", failed.indexedFiles, err)
	}
}

func TestIndexedFilesBoundedDeduplicatedAndOwned(t *testing.T) {
	e := &Engine{}
	for i := 0; i < maxIndexedFiles+10; i++ {
		e.addIndexedFilesLocked("root", []string{fmt.Sprintf("/files/%d.txt", i)})
	}
	e.addIndexedFilesLocked("root", []string{"/files/10.txt"})
	s := e.TaskState()
	if len(s.Files) != maxIndexedFiles || s.Files[0].Path != "/files/11.txt" || s.Files[len(s.Files)-1].Path != "/files/10.txt" || s.Files[0].IndexedAt == 0 {
		t.Fatalf("history not bounded/latest/deduplicated: %+v", s.Files)
	}
	s.Files[0].Path = "mutated"
	if e.TaskState().Files[0].Path == "mutated" {
		t.Fatal("task state exposes mutable history")
	}
	collector := &scanControl{}
	for i := 0; i < 1000; i++ {
		collector.addIndexedFiles([]string{fmt.Sprint(i)})
	}
	if len(collector.indexedFiles) != maxIndexedFiles {
		t.Fatal("per-pass collector exceeds history limit")
	}
}

func TestFilePathsSurviveNoticeCoalescing(t *testing.T) {
	n := mergeNotices(watchNotice{Direct: []string{"/files"}, Files: []string{"/files/one.txt"}}, watchNotice{Direct: []string{"/files"}, Files: []string{"/files/one.txt", "/files/two.txt"}})
	if len(n.Direct) != 1 || !reflect.DeepEqual(n.Files, []string{"/files/one.txt", "/files/two.txt"}) {
		t.Fatalf("file events lost when directory notices coalesce: %+v", n)
	}
}

func TestIndexedFilesWaitForSuccessfulPublication(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(rootPath, "baseline.txt"))
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: rootPath}}); err != nil {
		t.Fatal(err)
	}
	waitScanState(t, e, func(s State) bool {
		return s.Roots[0].Count == 1 && s.Roots[0].Scanning == nil && (s.Roots[0].Status == "ready" || s.Roots[0].Status == "partial")
	})
	if len(e.TaskState().Files) != 0 {
		t.Fatal("initial scan was reported as monitored updates")
	}
	// Directory listings may commit before the final checkpoint. A failed
	// publication must not turn those candidate paths into success records.
	if _, err = e.store.db.Exec(`CREATE TRIGGER fail_publication BEFORE UPDATE OF checkpoint ON roots BEGIN SELECT RAISE(FAIL, 'checkpoint unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	r := e.roots[0]
	e.mu.Unlock()
	path := filepath.Join(r.Path, "new.txt")
	writeTestFile(t, path)
	r.enqueue(watchNotice{Direct: []string{r.Path}, Files: []string{path}})
	waitScanState(t, e, func(s State) bool { return s.Roots[0].Status == "error" })
	if len(e.TaskState().Files) != 0 {
		t.Fatal("checkpoint failure reported files as indexed")
	}
}
