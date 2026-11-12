package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"xfile/internal/core"
)

func TestArchiveTypesPersistenceAndProtection(t *testing.T) {
	root, _ := core.Canonical(t.TempDir())
	s := &FileService{tasksPath: filepath.Join(root, "tasks")}
	defaults, err := s.ArchiveTypeRules()
	if err != nil || !reflect.DeepEqual(defaults, core.DefaultArchiveTypeRules()) {
		t.Fatal(defaults, err)
	}
	path := s.archiveTypesPath()
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	custom := core.ArchiveTypeRules{Categories: []core.ArchiveTypeCategory{{Name: "照片", Extensions: "JPG，PNG .jpg"}}, Other: "剩余", NoExtension: "无后缀"}
	saved, err := s.SaveArchiveTypeRules(custom)
	if err != nil || saved.Categories[0].Extensions != ".jpg .png" {
		t.Fatal(saved, err)
	}
	other := &FileService{tasksPath: s.tasksPath}
	reloaded, err := other.ArchiveTypeRules()
	if err != nil || !reflect.DeepEqual(saved, reloaded) {
		t.Fatal("restart lost settings", reloaded, err)
	}
	before, _ := os.ReadFile(path)
	if reflect.DeepEqual(initial, before) {
		t.Fatal("save did not update disk")
	}
	invalid := custom
	invalid.Other = "照片"
	if _, err = s.SaveArchiveTypeRules(invalid); err == nil {
		t.Fatal("invalid saved")
	}
	s.fileOperationRunning = true
	if _, err = s.SaveArchiveTypeRules(core.DefaultArchiveTypeRules()); err == nil {
		t.Fatal("save during operation allowed")
	}
	s.fileOperationRunning = false
	after, _ := os.ReadFile(path)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed save destroyed old settings")
	}
	if err = os.MkdirAll(s.tasksPath, 0700); err != nil {
		t.Fatal(err)
	}
	task := core.Task{ID: "example", Operation: "archive", Status: "succeeded"}
	if err = os.Mkdir(filepath.Join(s.tasksPath, task.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if err = core.AtomicJSON(filepath.Join(s.tasksPath, task.ID, "summary.json"), task); err != nil {
		t.Fatal(err)
	}
	if err = s.ClearTasks(); err != nil {
		t.Fatal(err)
	}
	reloaded, err = other.ArchiveTypeRules()
	if err != nil || !reflect.DeepEqual(saved, reloaded) {
		t.Fatal("clear logs erased settings", err)
	}
	if err = os.WriteFile(path, []byte("broken json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ArchiveTypeRules(); err == nil {
		t.Fatal("corrupt settings silently replaced")
	}
	after, _ = os.ReadFile(path)
	if string(after) != "broken json" {
		t.Fatal("corrupt file overwritten")
	}
}

func TestArchiveTypesChangeInvalidatesPreview(t *testing.T) {
	root, _ := core.Canonical(t.TempDir())
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "a.jpg"), []byte("photo"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "tasks")}
	c := core.ArchiveConfig{Source: source, Target: filepath.Join(source, "output"), Primary: "type", DateGranularity: "month", Duplicate: "suffix", Recursive: true}
	p, err := s.PreviewArchive(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	custom := core.DefaultArchiveTypeRules()
	custom.Categories[0].Name = "照片"
	if _, err = s.SaveArchiveTypeRules(custom); err != nil {
		t.Fatal(err)
	}
	if _, err = s.StartArchive(c, p.ID); err == nil {
		t.Fatal("old preview accepted after settings changed")
	}
	// Frontend-supplied rules cannot bypass the saved preferences.
	defaults := core.DefaultArchiveTypeRules()
	c.TypeRules = &defaults
	p, err = s.PreviewArchive(context.Background(), c)
	if err != nil || filepath.Base(filepath.Dir(p.Files[0].Target)) != "照片" {
		t.Fatal(p, err)
	}
	if _, err = os.Stat(c.Target); !os.IsNotExist(err) {
		t.Fatal("preview wrote target")
	}
	// Failed disk writes and initialization leave existing paths intact.
	blocked := filepath.Join(root, "blocked")
	if err = os.WriteFile(blocked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := &FileService{tasksPath: filepath.Join(blocked, "tasks")}
	if _, err = broken.ArchiveTypeRules(); err == nil {
		t.Fatal("initialization failure hidden")
	}
	if _, err = broken.SaveArchiveTypeRules(custom); err == nil {
		t.Fatal("disk failure hidden")
	}
	if bytes, _ := os.ReadFile(blocked); string(bytes) != "keep" {
		t.Fatal("failed write changed original")
	}
	// A malformed saved mapping blocks type previews; date-only plans still work.
	bytes, _ := json.Marshal(core.ArchiveTypeRules{Other: "其他", NoExtension: "其他"})
	if err = os.WriteFile(s.archiveTypesPath(), bytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreviewArchive(context.Background(), c); err == nil {
		t.Fatal("invalid saved mapping ignored")
	}
	c.Primary = "date"
	if _, err = s.PreviewArchive(context.Background(), c); err != nil {
		t.Fatal("unrelated dimension blocked", err)
	}
}
