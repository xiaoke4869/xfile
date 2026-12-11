package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type unreadableDirEntry struct{ os.DirEntry }

func (d unreadableDirEntry) Info() (os.FileInfo, error) { return nil, os.ErrPermission }

func TestListKeepsReadableEntriesAndLogsMetadataFailures(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"normal.txt", "restricted.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, entry := range entries {
		if entry.Name() == "restricted.txt" {
			entries[i] = unreadableDirEntry{entry}
		}
	}
	var logs bytes.Buffer
	s := &FileService{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	got, err := s.list(root, func(string) ([]os.DirEntry, error) { return entries, nil })
	if err != nil || len(got) != 2 || got[0].Name != "folder" || !got[0].Dir || got[1].Name != "normal.txt" || got[1].Size != 7 {
		t.Fatalf("readable entries lost: %+v, %v", got, err)
	}
	if !strings.Contains(logs.String(), "restricted.txt") || !strings.Contains(logs.String(), "level=WARN") {
		t.Fatalf("missing failed-entry diagnostic: %s", logs.String())
	}
	// An error reading the directory itself must not look like a successful empty listing.
	got, err = s.list(root, func(string) ([]os.DirEntry, error) { return entries[:1], os.ErrPermission })
	if !errors.Is(err, os.ErrPermission) || got != nil {
		t.Fatalf("directory failure hidden: %+v, %v", got, err)
	}
}

func TestListEmptyMissingAndOrdinaryDirectories(t *testing.T) {
	s := &FileService{}
	root := t.TempDir()
	got, err := s.List(root)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty directory: %+v, %v", got, err)
	}
	if _, err = s.List(filepath.Join(root, "missing")); !os.IsNotExist(err) {
		t.Fatalf("missing directory: %v", err)
	}
	file := filepath.Join(root, "file.txt")
	if err = os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.List(file); err == nil {
		t.Fatal("file accepted as directory")
	}
	got, err = s.List(root)
	if err != nil || len(got) != 1 || got[0].Name != "file.txt" || got[0].Size != 5 || got[0].Dir || got[0].Link || got[0].Modified <= 0 {
		t.Fatalf("ordinary directory metadata: %+v, %v", got, err)
	}
}
