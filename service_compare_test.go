package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"xfile/internal/core"
)

func compareServiceFixture(t *testing.T) (*FileService, core.CompareConfig) {
	t.Helper()
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := core.CompareConfig{Left: filepath.Join(root, "left"), Right: filepath.Join(root, "right"), Direction: "left_to_right", Conflict: "skip"}
	for _, p := range []string{c.Left, c.Right} {
		if err = os.Mkdir(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(c.Left, "a.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	return &FileService{tasksPath: filepath.Join(root, "logs")}, c
}
func awaitCompare(t *testing.T, s *FileService, id string) core.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task, err := s.CompareTask(id)
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		running := s.fileOperationRunning
		s.mu.Unlock()
		if !running {
			if task.ID != id {
				t.Fatal("wrong task", task.ID)
			}
			result, err := s.InspectTask(id)
			if err != nil {
				t.Fatal(err)
			}
			return result
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("task never finished")
	return core.Task{}
}
func TestCompareServicePlanLifecycle(t *testing.T) {
	s, c := compareServiceFixture(t)
	p, err := s.PreviewCompare(context.Background(), c, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.tasksPath); !os.IsNotExist(err) {
		t.Fatal("preview wrote logs", err)
	}
	if _, err = s.StartCompare(p.ID, 2); err == nil {
		t.Fatal("wrong revision accepted")
	}
	s.CancelComparePreview(1)
	if _, err = s.StartCompare(p.ID, 1); err == nil {
		t.Fatal("cancelled plan accepted")
	}
	if _, err = s.PreviewCompare(context.Background(), c, 1); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled revision restarted", err)
	}
	p, err = s.PreviewCompare(context.Background(), c, 3)
	if err != nil {
		t.Fatal(err)
	}
	s.CancelComparePreview(2)
	task, err := s.StartCompare(p.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(task.Items) > 0 || len(task.States) > 0 {
		t.Fatal("start leaked detailed notification")
	}
	result := awaitCompare(t, s, task.ID)
	if result.Status != "succeeded" || result.Moved != 1 || len(result.States) != 1 || result.States[0].State != "completed" {
		t.Fatalf("bad result %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(c.Right, "a.txt"))
	if err != nil || string(data) != "keep" {
		t.Fatal(err, string(data))
	}
	if _, err = s.StartCompare(p.ID, 3); err == nil {
		t.Fatal("plan executed twice")
	}
	if _, err = s.PrepareRecovery(task.ID, 1); err == nil {
		t.Fatal("copy entered move recovery")
	}
}
func TestCompareServiceExternalWriteAndStalePlan(t *testing.T) {
	s, c := compareServiceFixture(t)
	p, err := s.PreviewCompare(context.Background(), c, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.beginFileOperation(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreviewCompare(context.Background(), c, 2); !errors.Is(err, context.Canceled) {
		t.Fatal("preview during write", err)
	}
	s.finishFileOperation()
	if _, err = s.StartCompare(p.ID, 1); err == nil {
		t.Fatal("external write failed to invalidate cached plan")
	}
	p, err = s.PreviewCompare(context.Background(), c, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(c.Right, "a.txt"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	task, err := s.StartCompare(p.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	result := awaitCompare(t, s, task.ID)
	if result.Status != "stale_plan" || result.Moved != 0 {
		t.Fatal(result)
	}
	data, _ := os.ReadFile(filepath.Join(c.Right, "a.txt"))
	if string(data) != "existing" {
		t.Fatal("overwrote target")
	}
	c.Left = filepath.Dir(s.tasksPath)
	if _, err = s.PreviewCompare(context.Background(), c, 4); err == nil {
		t.Fatal("log overlap accepted")
	}
}
func TestCompareServiceLateResponsesAndStartupFailure(t *testing.T) {
	s, c := compareServiceFixture(t)
	var wg sync.WaitGroup
	for _, revision := range []int64{1, 2, 3, 4} {
		wg.Add(1)
		go func(revision int64) { defer wg.Done(); _, _ = s.PreviewCompare(context.Background(), c, revision) }(revision)
	}
	wg.Wait()
	s.mu.Lock()
	if s.compareRevision != 4 {
		t.Fatal("revision regressed")
	}
	s.mu.Unlock()
	p, err := s.PreviewCompare(context.Background(), c, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(s.tasksPath, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.StartCompare(p.ID, 5); err == nil {
		t.Fatal("invalid log directory accepted")
	}
	s.mu.Lock()
	busy := s.fileOperationRunning
	s.mu.Unlock()
	if busy {
		t.Fatal("startup failure retained write lock")
	}
}

func TestCompareReportExportAndMissingArtifacts(t *testing.T) {
	s, c := compareServiceFixture(t)
	p, err := s.PreviewCompare(context.Background(), c, 1)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.StartCompare(p.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	result := awaitCompare(t, s, task.ID)
	export := t.TempDir()
	if err = s.exportReportFiles(result, export); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"summary.json", "plan.json", "moves.csv", "operations.jsonl", "report.md"} {
		if _, err = os.Stat(filepath.Join(export, name)); err != nil {
			t.Fatal(name, err)
		}
	}
	if err = os.Remove(filepath.Join(result.Directory, "moves.csv")); err != nil {
		t.Fatal(err)
	}
	export = t.TempDir()
	if err = s.exportReportFiles(result, export); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(export, "导出说明.txt")); err != nil {
		t.Fatal("missing-artifact note absent", err)
	}
	if err = os.Mkdir(filepath.Join(result.Directory, "moves.csv"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = s.exportReportFiles(result, t.TempDir()); err == nil {
		t.Fatal("read error silently ignored")
	}
}
