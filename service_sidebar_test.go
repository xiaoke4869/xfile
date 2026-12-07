package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
	"xfile/internal/core"
)

func TestSidebarPersistsAcrossRestartReplacementAndLogCleanup(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "user-data", "sidebar.json")
	s := &FileService{sidebarPath: config, tasksPath: filepath.Join(root, "user-data", "tasks")}
	if state, err := s.LoadSidebar(); err != nil || state != nil {
		t.Fatalf("first run: %v %v", state, err)
	}
	file := filepath.Join(root, "source", "中文 文件.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	state := SidebarState{Version: 1, Width: 280, Hidden: true, Favorites: []SidebarFavorite{{file, false}, {filepath.Dir(file), true}, {file, false}, {filepath.Join(root, "disconnected"), true}}}
	saved, err := s.SaveSidebar(state)
	if err != nil || len(saved.Favorites) != 3 {
		t.Fatalf("save/deduplicate: %+v %v", saved, err)
	}
	program := filepath.Join(root, "install", "XFile")
	if err := os.MkdirAll(filepath.Dir(program), 0700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"old program", "replacement program"} {
		if err := os.WriteFile(program, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	journal := filepath.Join(s.tasksPath, "old")
	if err := os.MkdirAll(journal, 0700); err != nil {
		t.Fatal(err)
	}
	if err := core.AtomicJSON(filepath.Join(journal, "summary.json"), core.Task{ID: "old", Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearTasks(); err != nil {
		t.Fatal(err)
	}
	logs := &systemLog{dir: filepath.Dir(config), now: time.Now}
	if err := os.WriteFile(filepath.Join(logs.dir, "xfile-2020-01-01.log"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := logs.Write([]byte("new log")); err != nil {
		t.Fatal(err)
	}
	restarted := &FileService{sidebarPath: config}
	loaded, err := restarted.LoadSidebar()
	if err != nil || loaded == nil || !reflect.DeepEqual(*loaded, saved) {
		t.Fatalf("restart/replacement/log cleanup lost state: %+v %v", loaded, err)
	}
	// Canceling a favorite must not delete its source.
	loaded.Favorites = loaded.Favorites[1:]
	if _, err := restarted.SaveSidebar(*loaded); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "untouched" {
		t.Fatalf("source changed: %q %v", data, err)
	}
	if files, err := filepath.Glob(filepath.Join(filepath.Dir(config), ".xfile-state-*")); err != nil || len(files) != 0 {
		t.Fatalf("temporary state files left: %v %v", files, err)
	}
}

func TestSidebarRejectsCorruptUnreadableAndInvalidConfiguration(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "sidebar.json")
	s := &FileService{sidebarPath: config}
	valid := SidebarState{Version: 1, Width: 220, Favorites: []SidebarFavorite{{filepath.Join(root, "missing.txt"), false}}}
	for _, content := range []string{`{"version":`, `null`, `{"version":2}`, `{"version":1,"favorites":[{"path":"relative"}]}`} {
		if err := os.WriteFile(config, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.LoadSidebar(); err == nil {
			t.Fatalf("accepted corrupt configuration: %s", content)
		}
		if _, err := s.SaveSidebar(valid); err == nil {
			t.Fatal("overwrote corrupt configuration")
		}
		if data, err := os.ReadFile(config); err != nil || string(data) != content {
			t.Fatalf("original not retained: %q %v", data, err)
		}
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSidebar(valid); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(config)
	invalid := valid
	invalid.Favorites = []SidebarFavorite{{"relative", true}}
	if _, err := s.SaveSidebar(invalid); err == nil {
		t.Fatal("saved invalid input")
	}
	after, _ := os.ReadFile(config)
	if string(before) != string(after) {
		t.Fatal("invalid write changed saved state")
	}
	if _, err := (&FileService{}).SaveSidebar(valid); err == nil {
		t.Fatal("missing data directory silently fell back")
	}
	// A file in place of the parent directory reliably fails even when running as root.
	s.sidebarPath = filepath.Join(config, "sidebar.json")
	if _, err := s.SaveSidebar(valid); err == nil {
		t.Fatal("unwritable location accepted")
	}
	if data, _ := os.ReadFile(config); string(data) != string(before) {
		t.Fatal("failed save changed the original")
	}
}

func TestFavoriteEntriesInspectMixedPathsWithoutChangingFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, dir := range []string{first, second} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "同名.txt"), []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{filepath.Join(first, "同名.txt"), first, filepath.Join(second, "同名.txt"), "relative", filepath.Join(root, "missing")}
	issues := 2
	link := filepath.Join(root, "link")
	if err := os.Symlink(first, link); err == nil {
		paths = append(paths, link)
		issues++
	}
	if runtime.GOOS != "windows" {
		paths = append(paths, os.DevNull)
		issues++
	}
	result := (&FileService{}).FavoriteEntries(paths)
	if len(result.Entries) != 3 || len(result.Issues) != issues || result.Entries[0].Dir || !result.Entries[1].Dir || result.Entries[2].Dir {
		t.Fatalf("mixed inspection: %+v", result)
	}
	for _, entry := range []core.Entry{result.Entries[0], result.Entries[2]} {
		data, err := os.ReadFile(entry.Path)
		if err != nil || string(data) != "source" {
			t.Fatalf("source changed: %q %v", data, err)
		}
	}
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	if missing := (&FileService{}).FavoriteEntries(paths[:1]); len(missing.Entries) != 0 || len(missing.Issues) != 1 {
		t.Fatalf("missing favorite still opened: %+v", missing)
	}
}
