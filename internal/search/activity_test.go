package search

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTaskActivityLifecycleAndQuietJournalPoll(t *testing.T) {
	r := &rootIndex{Root: Root{ID: "root", Path: t.TempDir()}, status: "ready", available: true}
	e := &Engine{roots: []*rootIndex{r}, signals: make(chan struct{}, 1)}
	e.beginBatch(r, "changes", []string{""}, nil, true)
	r.status = "catching_up"
	if s := e.TaskState(); s.Roots[0].Batch != nil || s.Roots[0].Status != "ready" || len(s.History) != 0 {
		t.Fatalf("idle USN check leaked as scanning: %+v", s)
	}
	e.mu.Lock()
	e.finishBatchLocked(r, "ready", "", true)
	e.mu.Unlock()
	if len(e.TaskState().History) != 0 {
		t.Fatal("unchanged poll created history")
	}
	e.beginBatch(r, "changes", []string{""}, nil, true)
	p := filepath.Join(r.Path, "changed")
	e.batchScope(r, nil, []string{p, p})
	_, report, finish := e.beginDirectory(context.Background(), r, p)
	report(2, 7)
	finish()
	_, report, finish = e.beginDirectory(context.Background(), r, r.Path)
	report(1, 3)
	finish()
	s := e.TaskState()
	if b := s.Roots[0].Batch; b == nil || b.Reason != "changes" || b.ScopeCount != 1 || b.Directories != 2 || b.Files != 10 || b.Path != r.Path {
		t.Fatalf("live progress/scope lost: %+v", b)
	}
	// Both active snapshots and history must own their path slices.
	s.Roots[0].Batch.Paths[0] = "mutated"
	s.History[0].Paths[0] = "mutated again"
	if e.TaskState().History[0].Paths[0] != p {
		t.Fatal("state aliases mutable activity")
	}
	e.mu.Lock()
	e.finishBatchLocked(r, "partial", "permission denied", false)
	e.mu.Unlock()
	s = e.TaskState()
	if s.Roots[0].Batch != nil || len(s.History) != 1 || s.History[0].Status != "partial" || s.History[0].Error != "permission denied" || s.History[0].Finished < s.History[0].Started {
		t.Fatalf("completion lost result: %+v", s)
	}
	e.beginBatch(r, "manual", nil, nil, false)
	e.mu.Lock()
	e.finishBatchLocked(r, "cancelled", "", false)
	e.mu.Unlock()
	if b := e.TaskState().History[1]; b.Status != "cancelled" || !b.Full {
		t.Fatalf("cancelled full pass: %+v", b)
	}
	e.beginBatch(r, "changes", []string{""}, nil, true)
	e.mu.Lock()
	e.finishBatchLocked(r, "error", "checkpoint write failed", true)
	e.mu.Unlock()
	if b := e.TaskState().History[2]; b.Status != "error" || b.Error != "checkpoint write failed" {
		t.Fatalf("quiet checkpoint failure disappeared: %+v", b)
	}
}

func TestTaskActivityBoundedHistoryAndMergedCauses(t *testing.T) {
	a := &rootIndex{Root: Root{ID: "a", Path: "/a"}}
	b := &rootIndex{Root: Root{ID: "b", Path: "/b"}}
	e := &Engine{roots: []*rootIndex{a, b}, signals: make(chan struct{}, 1)}
	e.beginBatch(a, "initial", nil, nil, false)
	first := a.batch.ID
	paths := make([]string, maxBatchPaths+5)
	for i := range paths {
		paths[i] = fmt.Sprintf("/b/%d", i)
	}
	for i := 0; i < 80; i++ {
		e.beginBatch(b, "calibration", nil, paths, false)
		e.mu.Lock()
		e.finishBatchLocked(b, "ready", "", false)
		e.mu.Unlock()
	}
	s := e.TaskState()
	if len(s.History) != maxBatchHistory || s.History[0].ID != first || s.History[0].Status != "running" {
		t.Fatal("evicted running pass or exceeded history bound")
	}
	last := s.History[len(s.History)-1]
	if last.ScopeCount != len(paths) || len(last.Paths) != maxBatchPaths || last.Status != "succeeded" {
		t.Fatalf("unbounded paths or invalid completion: %+v", last)
	}
	for _, reason := range []string{"configuration", "manual", "recovery"} {
		for _, notices := range [][2]watchNotice{{{Reason: reason, Full: true}, {Direct: []string{"/changed"}}}, {{Direct: []string{"/changed"}}, {Reason: reason, Full: true}}} {
			if n := mergeNotices(notices[0], notices[1]); n.Reason != reason || !n.Full {
				t.Fatalf("merged trigger lost: %+v", n)
			}
		}
	}
	tooMany := make([]string, maxPendingPaths+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprint(i)
	}
	if n := mergeNotices(watchNotice{}, watchNotice{Direct: tooMany}); !n.Full || n.Reason != "recovery" {
		t.Fatalf("capacity recovery mislabelled: %+v", n)
	}
}

func TestEngineTaskBatchesFollowChangesAndManualRebuild(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: root}}); err != nil {
		t.Fatal(err)
	}
	waitBatch := func(reason string) ScanBatch {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			for _, batch := range e.TaskState().History {
				if batch.Reason == reason && batch.Status != "running" {
					return batch
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no completed %s batch: %+v", reason, e.TaskState())
		return ScanBatch{}
	}
	if b := waitBatch("initial"); b.Directories != 1 || !b.Full {
		t.Fatalf("invalid initial work: %+v", b)
	}
	if len(e.TaskState().Files) != 0 {
		t.Fatal("initial scan created file update records")
	}
	if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	// The index has no search-window owner; activity must still update.
	e.CloseOwner("closed-search-window")
	e.mu.Lock()
	r := e.roots[0]
	e.mu.Unlock()
	r.enqueue(watchNotice{Direct: []string{r.Path, r.Path}})
	if b := waitBatch("changes"); b.Files != 1 || b.ScopeCount != 1 || b.Paths[0] != r.Path {
		t.Fatalf("file-triggered update missing: %+v", b)
	}
	if files := e.TaskState().Files; len(files) != 1 || files[0].Path != filepath.Join(r.Path, "new.txt") {
		t.Fatalf("completed file update not published: %+v", files)
	}
	if err := e.Rebuild(r.ID); err != nil {
		t.Fatal(err)
	}
	if b := waitBatch("manual"); !b.Full || b.Files != 1 {
		t.Fatalf("manual rebuild missing: %+v", b)
	}
	if len(e.TaskState().Files) != 1 {
		t.Fatal("manual rebuild added file history")
	}
}
