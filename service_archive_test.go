package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"xfile/internal/core"
)

func TestArchiveStartRejectsScanLimitBeforeMoving(t *testing.T) {
	root, _ := core.Canonical(t.TempDir())
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "keep.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	c := core.ArchiveConfig{Source: source, Target: filepath.Join(root, "target"), Primary: "size", DateGranularity: "month", Duplicate: "suffix", Recursive: true}
	if err := os.Mkdir(c.Target, 0755); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewArchiveWithRevision(context.Background(), c, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < core.ArchiveScanLimit; i++ {
		if err = os.Mkdir(filepath.Join(source, fmt.Sprintf(".hidden-%05d", i)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.StartArchive(c, p.ID); err == nil || !strings.Contains(err.Error(), "10000") {
		t.Fatal("execution bypassed limit", err)
	}
	if s.fileOperationRunning {
		t.Fatal("failed preflight retained operation lock")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
		t.Fatal("preflight modified source", err)
	}
	if entries, err := os.ReadDir(c.Target); err != nil || len(entries) != 0 {
		t.Fatal("preflight changed target", err)
	}
	if _, err = os.Stat(s.tasksPath); !os.IsNotExist(err) {
		t.Fatal("preflight created logs", err)
	}
}

func TestArchivePreviewRevisionCancellation(t *testing.T) {
	s := &FileService{tasksPath: filepath.Join(t.TempDir(), "logs")}
	old, cancel := context.WithCancel(context.Background())
	s.archivePreviewCancel = cancel
	s.archivePreviewRevision = 1
	// New requests replace the running context even when their config fails validation.
	if _, err := s.PreviewArchiveWithRevision(context.Background(), core.ArchiveConfig{}, 2); err == nil {
		t.Fatal("invalid config accepted")
	}
	if !errors.Is(old.Err(), context.Canceled) {
		t.Fatal("older scan still running")
	}
	s.CancelArchivePreview(4)
	if _, err := s.PreviewArchiveWithRevision(context.Background(), core.ArchiveConfig{}, 3); !errors.Is(err, context.Canceled) {
		t.Fatal("late preview started after cancellation", err)
	}
	current, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.archivePreviewCancel = cancel
	s.archivePreviewRevision = 5
	s.CancelArchivePreview(4)
	if current.Err() != nil {
		t.Fatal("late cancellation stopped newer scan")
	}
	s.CancelArchivePreview(5)
	if !errors.Is(current.Err(), context.Canceled) {
		t.Fatal("manual cancellation ignored")
	}
}

func TestArchiveServiceSafetyAndJournal(t *testing.T) {
	root, _ := core.Canonical(t.TempDir())
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "a.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	c := core.ArchiveConfig{Source: source, Target: filepath.Join(source, "归档结果"), Primary: "type", DateGranularity: "month", Duplicate: "suffix", Recursive: true}
	p, err := s.PreviewArchive(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.tasksPath); !os.IsNotExist(err) {
		t.Fatal("preview created logs")
	}
	s.fileOperationRunning = true
	if _, err = s.StartArchive(c, p.ID); err == nil {
		t.Fatal("concurrent write allowed")
	}
	s.fileOperationRunning = false
	if err = os.WriteFile(filepath.Join(source, "b.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.StartArchive(c, p.ID); err == nil {
		t.Fatal("stale preview accepted")
	}
	p, err = s.PreviewArchive(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	changed := c
	changed.Primary = "size"
	if _, err = s.StartArchive(changed, p.ID); err == nil {
		t.Fatal("changed config accepted")
	}
	for _, bad := range []core.ArchiveConfig{
		{Source: root, Target: c.Target}, {Source: source, Target: filepath.Join(s.tasksPath, "child")},
	} {
		if _, err = s.PreviewArchive(context.Background(), bad); err == nil {
			t.Fatal("logs unprotected")
		}
	}
	target := filepath.Join(c.Target, "文档")
	if err = os.MkdirAll(target, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(target, "a.txt"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.StartArchive(c, p.ID); err == nil {
		t.Fatal("changed target accepted")
	}
	p, err = s.PreviewArchive(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.StartArchive(c, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := s.fileOperationRunning
		s.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, err = s.ArchiveTask(task.ID)
	if err != nil || task.Status != "succeeded" || task.Moved != 2 {
		t.Fatal(task, err)
	}
	tasks, err := s.Tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Operation != "archive" {
		t.Fatal(tasks, err)
	}
	detail, err := s.InspectTask(task.ID)
	if err != nil || len(detail.Items) != 2 {
		t.Fatal(detail, err)
	}
	if b, err := os.ReadFile(filepath.Join(target, "a__2.txt")); err != nil || string(b) != "keep" {
		t.Fatal(string(b), err)
	}
	if b, _ := os.ReadFile(filepath.Join(target, "a.txt")); string(b) != "existing" {
		t.Fatal("existing overwritten")
	}
	if _, err = os.Stat(filepath.Join(task.Directory, "plan.json")); err != nil {
		t.Fatal(err)
	}
}
