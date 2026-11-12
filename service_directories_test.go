package main

import (
	"os"
	"path/filepath"
	"testing"
	"xfile/internal/core"
)

func TestTextDirectoriesServiceProtectionAndStalePreview(t *testing.T) {
	root, _ := core.Canonical(t.TempDir())
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	p, err := s.PreviewTextDirectories(root, "project/a\nproject/b", "paths")
	if err != nil || p.Create != 3 {
		t.Fatal(p, err)
	}
	if _, err = os.Stat(s.tasksPath); !os.IsNotExist(err) {
		t.Fatal("preview created logs")
	}
	if _, err = s.PreviewTextDirectories(root, "logs/child", "paths"); err == nil {
		t.Fatal("journal path allowed")
	}
	s.fileOperationRunning = true
	if _, err = s.CreateTextDirectories(root, "project/a\nproject/b", "paths", p.ID); err == nil {
		t.Fatal("concurrent operation accepted")
	}
	s.fileOperationRunning = false
	if err = os.WriteFile(filepath.Join(root, "project"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateTextDirectories(root, "project/a\nproject/b", "paths", p.ID); err == nil {
		t.Fatal("stale preview accepted")
	}
	if b, err := os.ReadFile(filepath.Join(root, "project")); err != nil || string(b) != "keep" {
		t.Fatal("conflict overwritten")
	}
	p, err = s.PreviewTextDirectories(root, "other/a\nother/b", "paths")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.CreateTextDirectories(root, "other/a\nother/b", "paths", p.ID)
	if err != nil || len(r.Items) != 3 {
		t.Fatal(r, err)
	}
	tasks, err := s.Tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Operation != "create_directories" || tasks[0].Moved != 3 {
		t.Fatal(tasks, err)
	}
	for _, item := range r.Items {
		if item.Error != "" {
			t.Fatal(item)
		}
	}
}
