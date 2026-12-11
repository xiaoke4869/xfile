package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestSharedClipboardCopyCutAndSourceIdentity(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs"), windowIDs: map[string]uint{"main": 1}}
	source := filepath.Join(root, "item.txt")
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetFileClipboard([]string{source}, false); err != nil {
		t.Fatal(err)
	}
	view := s.FileClipboard()
	view.Paths[0] = "changed"
	if s.FileClipboard().Paths[0] != source {
		t.Fatal("clipboard snapshot aliases shared state")
	}
	if _, err := s.PasteFileClipboard(context.Background(), target); err == nil {
		t.Fatal("unregistered window pasted")
	}
	mainCtx := context.WithValue(context.Background(), application.WindowKey, targetDirectoryWindow{name: "main"})
	result, err := s.PasteFileClipboard(mainCtx, target)
	if err != nil || len(result.Items) != 1 || result.Items[0].Error != "" {
		t.Fatalf("copy: %+v %v", result, err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("copy removed source", err)
	}
	if _, err := s.SetFileClipboard([]string{source}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("cut moved before paste", err)
	}
	result, err = s.pasteFileClipboard(target)
	if err != nil || len(result.Items) != 1 || result.Items[0].Error != "" {
		t.Fatalf("cut paste: %+v %v", result, err)
	}
	if result.Items[0].Target == filepath.Join(target, "item.txt") {
		t.Fatal("same-name destination was overwritten")
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("successful cut kept source", err)
	}
	if len(s.FileClipboard().Paths) != 0 {
		t.Fatal("successful cut remained in clipboard")
	}
	if err := os.WriteFile(source, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetFileClipboard([]string{source}, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(source, source+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pasteFileClipboard(target); err == nil {
		t.Fatal("replacement source accepted")
	}
	if len(s.FileClipboard().Paths) != 1 {
		t.Fatal("failed cut lost clipboard")
	}
}

func TestCutClipboardKeepsOnlyFailedSources(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	source, already := filepath.Join(root, "move.txt"), filepath.Join(target, "stay.txt")
	for _, path := range []string{source, already} {
		if err := os.WriteFile(path, []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	if _, err := s.SetFileClipboard([]string{source, already}, true); err != nil {
		t.Fatal(err)
	}
	result, err := s.pasteFileClipboard(target)
	if err != nil || len(result.Items) != 2 || result.Items[0].Error != "" || result.Items[1].Error == "" {
		t.Fatalf("partial cut: %+v %v", result, err)
	}
	remaining := s.FileClipboard()
	if !remaining.Cut || len(remaining.Paths) != 1 || remaining.Paths[0] != already {
		t.Fatalf("failed item was lost: %+v", remaining)
	}
	if _, err := os.Stat(already); err != nil {
		t.Fatal("failed item changed", err)
	}
}
