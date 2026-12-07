package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"xfile/internal/core"
)

func TestFeaturePreviewSessionsAndExecution(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	if err = os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(source, "a.txt"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	config := core.Config{Sources: []core.Source{{Path: source}}, Target: filepath.Join(root, "merge"), Mode: "merge"}
	merge, err := s.preview("merge:1", config, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	config.Mode = "extract"
	config.Target = filepath.Join(root, "extract")
	extract, err := s.preview("extract:2", config, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ session, id string }{{"merge:1", merge.ID}, {"extract:2", extract.ID}} {
		page, err := s.planPage(check.session, check.id, 0, false)
		if err != nil || len(page.([]core.File)) != 1 {
			t.Fatalf("session overwritten: %s %v %v", check.session, page, err)
		}
	}
	if _, err = s.start("extract:2", merge.ID, merge.Revision); err == nil {
		t.Fatal("cross-window plan accepted")
	}
	// A closed session's old work is cancelled; opening another generation starts
	// with fresh revisions and does not touch other windows' state.
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.mergePreviews["merge:1"].previewCancel = cancel
	s.mergePreviews["merge:1"].invalidate()
	delete(s.mergePreviews, "merge:1")
	s.mu.Unlock()
	if ctx.Err() == nil {
		t.Fatal("closed preview not cancelled")
	}
	if _, err = s.planPage("extract:2", extract.ID, 0, false); err != nil {
		t.Fatal(err)
	}
	config.Mode = "merge"
	config.Target = filepath.Join(root, "reopened")
	if _, err = s.preview("merge:3", config, 1, true); err != nil {
		t.Fatal("reopened window inherited old revision", err)
	}
	id, err := s.start("extract:2", extract.ID, extract.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.planPage("merge:3", merge.ID, 0, false); err == nil {
		t.Fatal("write did not invalidate other plans")
	}
	deadline := time.Now().Add(10 * time.Second)
	for s.WindowState().Running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	snapshot := s.WindowState()
	if snapshot.Running || snapshot.Task.ID != id || snapshot.Task.Status != "succeeded" || snapshot.FilesVersion != 1 {
		t.Fatalf("bad state: %+v", snapshot)
	}
	data, err := os.ReadFile(filepath.Join(root, "extract", "a.txt"))
	if err != nil || string(data) != "original" {
		t.Fatalf("wrong target %q %v", data, err)
	}
	if _, err = os.Stat(filepath.Join(root, "merge", "a.txt")); !os.IsNotExist(err) {
		t.Fatal("wrote another window's target")
	}
}

func TestWindowCloseOwnershipAndCancelID(t *testing.T) {
	s := &FileService{taskRunning: true, task: core.Task{ID: "active", Status: "running"}, windowTasks: map[string]string{"feature-merge": "active"}}
	if s.canCloseLocked("feature-merge", false) {
		t.Fatal("owner can close while running")
	}
	if !s.canCloseLocked("feature-extract", false) || !s.canCloseLocked("main", false) {
		t.Fatal("idle window cannot close")
	}
	if s.canCloseLocked("main", true) {
		t.Fatal("last window can close with a task")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.taskCancel = cancel
	if err := s.WindowCancel("old"); err == nil || ctx.Err() != nil {
		t.Fatal("stale cancellation accepted")
	}
	if err := s.WindowCancel("active"); err != nil || ctx.Err() == nil {
		t.Fatal("active cancellation failed", err)
	}
	s.taskRunning = false
	s.taskCancel = nil
	s.windowJobs = map[string]int{"feature-structure": 1}
	if s.canCloseLocked("feature-structure", false) {
		t.Fatal("synchronous write can close")
	}
	if !s.canCloseLocked("feature-extract", false) {
		t.Fatal("unrelated job blocks idle close")
	}
}

func TestWindowSnapshotAfterFileOperationAndLogDeletion(t *testing.T) {
	root := t.TempDir()
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	if _, err := s.CreateFolder(root, "new"); err != nil {
		t.Fatal(err)
	}
	state := s.WindowState()
	if state.Running || state.Task.Operation != "create_folder" || state.Task.Status != "succeeded" || state.FilesVersion != 1 {
		t.Fatalf("missing final task: %+v", state)
	}
	if err := s.DeleteTask(state.Task.ID); err != nil {
		t.Fatal(err)
	}
	if next := s.WindowState(); next.LogsVersion != 1 || next.Task.ID != "" {
		t.Fatalf("log version: %+v", next)
	}
	if s.Theme("dark") != "dark" || s.Theme("light") != "dark" {
		t.Fatal("new window overwrote theme")
	}
	s.SetTheme("light")
	if s.Theme("system") != "light" {
		t.Fatal("theme change not shared")
	}
}

func TestClosedWindowCannotStartWork(t *testing.T) {
	s := &FileService{}
	if _, err := s.windowJob(context.Background()); err == nil {
		t.Fatal("windowless write accepted")
	}
	if len(s.windowJobs) != 0 {
		t.Fatal("rejected work was registered")
	}
}

func TestMergeTaskRemainsReadableAfterAnotherTask(t *testing.T) {
	s := &FileService{task: core.Task{ID: "merge", Status: "succeeded"}, fileTask: core.Task{ID: "other", Status: "running"}, fileOperationRunning: true}
	task, err := s.WindowMergeTask("merge")
	if err != nil || task.ID != "merge" || task.Status != "succeeded" {
		t.Fatalf("wrong merge result: %+v %v", task, err)
	}
}
