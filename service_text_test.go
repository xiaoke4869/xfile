package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xfile/internal/core"
)

func TestTextFilesRoundTripAndProtection(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	assertContent := func(path, expected string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != expected {
			t.Fatalf("%s: got %q, expected %q: %v", path, data, expected, err)
		}
	}
	file, err := s.CreateTextFile(root, "中文 文本.TXT", "第一行\nsecond line\n")
	if err != nil || file.Version == "" {
		t.Fatalf("create: %+v %v", file, err)
	}
	assertContent(file.Path, file.Content)
	loaded, err := s.ReadTextFile(file.Path)
	if err != nil || loaded != file {
		t.Fatalf("read: %+v %v", loaded, err)
	}
	if _, err = s.CreateTextFile(root, "中文 文本.TXT", "overwrite"); err == nil {
		t.Fatal("duplicate replaced file")
	}
	assertContent(file.Path, file.Content)
	updated, err := s.SaveTextFile(file.Path, "修改后", file.Version)
	if err != nil || updated.Version == file.Version {
		t.Fatalf("save: %+v %v", updated, err)
	}
	assertContent(file.Path, "修改后")
	if _, err = s.SaveTextFile(file.Path, "stale", file.Version); err == nil {
		t.Fatal("stale save accepted")
	}
	assertContent(file.Path, "修改后")
	if err = os.WriteFile(file.Path, []byte("external edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveTextFile(file.Path, "overwrite", updated.Version); err == nil {
		t.Fatal("external edit overwritten")
	}
	assertContent(file.Path, "external edit")
	if err = os.Remove(file.Path); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveTextFile(file.Path, "recreate", updated.Version); err == nil {
		t.Fatal("deleted file recreated")
	}
	for _, name := range []string{"", "..", "../escape.txt", `sub\escape.txt`, "bad\x00.txt", "bad?.txt", "trailing.txt "} {
		if _, err = s.CreateTextFile(root, name, "content"); err == nil {
			t.Fatalf("invalid name accepted: %q", name)
		}
	}
	for _, invalid := range []string{"binary\x00text", string([]byte{0xff, 0xfe})} {
		if _, err = s.CreateTextFile(root, "invalid.txt", invalid); err == nil {
			t.Fatal("invalid text created")
		}
		path := filepath.Join(root, "binary.txt")
		if err = os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = s.ReadTextFile(path); err == nil {
			t.Fatal("binary text read")
		}
	}
	if _, err = s.CreateTextFile(s.tasksPath, "journal.txt", "protected"); err == nil {
		t.Fatal("log path accepted")
	}
	if _, err = s.CreateTextFile("relative", "file.txt", "relative"); err == nil {
		t.Fatal("relative directory accepted")
	}
	if _, err = s.ReadTextFile("relative.txt"); err == nil {
		t.Fatal("relative read accepted")
	}
	dir := filepath.Join(root, "directory.txt")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReadTextFile(dir); err == nil {
		t.Fatal("directory read accepted")
	}
	if _, err = s.CreateTextFile(root, "directory.txt", "overwrite"); err == nil || !strings.Contains(err.Error(), "同名") {
		t.Fatal("directory collision accepted")
	}
	s.taskRunning = true
	if _, err = s.CreateTextFile(root, "busy.txt", "busy"); err == nil {
		t.Fatal("busy create accepted")
	}
	s.taskRunning = false
	for _, initial := range []string{"\ufeff原文\r\n下一行\r\n", "原文\r下一行\r", "原文\n下一行\n", ""} {
		name := filepath.Join(root, "format.txt")
		if err = os.WriteFile(name, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
		text, err := s.ReadTextFile(name)
		if err != nil || strings.Contains(text.Content, "\r") || strings.HasPrefix(text.Content, "\ufeff") {
			t.Fatalf("format read: %+v %v", text, err)
		}
		result, err := s.SaveTextFile(name, "新文\n末行\n", text.Version)
		if err != nil || result.Content != "新文\n末行\n" {
			t.Fatalf("format save: %+v %v", result, err)
		}
		expected := "新文\n末行\n"
		if strings.Contains(initial, "\r\n") {
			expected = "\ufeff新文\r\n末行\r\n"
		} else if strings.Contains(initial, "\r") {
			expected = "新文\r末行\r"
		}
		assertContent(name, expected)
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("permissions changed: %v %v", info, err)
		}
	}
	readonly, err := s.ReadTextFile(filepath.Join(root, "format.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(readonly.Path, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(readonly.Path, 0600)
	if _, err = s.SaveTextFile(readonly.Path, "overwrite", readonly.Version); err == nil {
		t.Fatal("readonly file overwritten")
	}
	assertContent(readonly.Path, readonly.Content)
	link := filepath.Join(root, "link.txt")
	if err = os.Symlink(readonly.Path, link); err == nil {
		if _, err = s.ReadTextFile(link); err == nil {
			t.Fatal("symlink read accepted")
		}
		if _, err = s.CreateTextFile(root, "link.txt", "overwrite"); err == nil || !strings.Contains(err.Error(), "同名") {
			t.Fatal("symlink overwritten")
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".xfile-text-") {
			t.Fatalf("temporary file leaked: %s", entry.Name())
		}
	}
}

func TestTextFilesIgnoreExtensionsAndClassifyContent(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	for _, name := range []string{"note.md", "data.json", "main.go", "README", ".env", "unknown.xyz", "text.png"} {
		file, err := s.CreateTextFile(root, name, "中文文本\n")
		if err != nil || filepath.Base(file.Path) != name {
			t.Fatalf("create %s: %+v %v", name, file, err)
		}
		opened, err := s.ReadTextFileForOpen(file.Path)
		if err != nil || opened == nil || *opened != file {
			t.Fatalf("default text open %s: %+v %v", name, opened, err)
		}
		updated, err := s.SaveTextFile(file.Path, "updated\n", opened.Version)
		if err != nil || updated.Path != file.Path || updated.Content != "updated\n" {
			t.Fatalf("save %s: %+v %v", name, updated, err)
		}
	}
	for i, content := range []string{"\x89PNG\r\n\x1a\n", "%PDF-1.7\n", "binary\x00text", string([]byte{0xff, 0xfe, 0, 0}), strings.Repeat("a", 8192) + "\x00"} {
		path := filepath.Join(root, fmt.Sprintf("binary-%d.txt", i))
		if err = os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if file, err := s.ReadTextFileForOpen(path); err != nil || file != nil {
			t.Fatalf("binary should use system app: %+v %v", file, err)
		}
		if _, err = s.ReadTextFile(path); !errors.Is(err, errNotText) {
			t.Fatalf("explicit editor accepted binary: %v", err)
		}
	}
	for _, path := range []string{filepath.Join(root, "missing.json"), root, filepath.Join(s.tasksPath, "log.json")} {
		if _, err := s.ReadTextFileForOpen(path); err == nil {
			t.Fatalf("filesystem/protection error was treated as binary: %s", path)
		}
	}
}

func TestTextSaveFailurePreservesFile(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	file, err := s.CreateTextFile(root, "original.txt", "must survive")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0700)
	probe, probeErr := os.CreateTemp(root, ".probe-*")
	if probeErr == nil {
		probe.Close()
		os.Remove(probe.Name())
		t.Skip("directory permissions are not enforced on this platform/user")
	}
	if _, err = s.SaveTextFile(file.Path, "replacement", file.Version); err == nil {
		t.Fatal("save in unwritable directory accepted")
	}
	for _, name := range []string{"renamed.md", "ORIGINAL.TXT"} {
		if _, err = s.SaveTextFileNamed(file.Path, name, "replacement", file.Version); err == nil {
			t.Fatalf("rename in unwritable directory accepted: %s", name)
		}
	}
	data, err := os.ReadFile(file.Path)
	if err != nil || string(data) != "must survive" {
		t.Fatalf("failed save damaged original: %q %v", data, err)
	}
	if s.fileOperationRunning {
		t.Fatal("failed save kept operation lock")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(file.Path) {
		t.Fatalf("failed save left partial files: %+v %v", entries, err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveTextFile(file.Path, "retry succeeds", file.Version); err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
	file, err = s.ReadTextFile(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveTextFileNamed(file.Path, "retry.md", file.Content, file.Version); err != nil {
		t.Fatalf("rename retry after failure: %v", err)
	}
}

func TestTextSaveWithNameChange(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{tasksPath: filepath.Join(root, "logs")}
	file, err := s.CreateTextFile(root, "original.txt", "\ufeff原文\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(file.Path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"renamed.md", "RENAMED.MD", "README"} {
		source := file.Path
		file, err = s.SaveTextFileNamed(source, name, "修改后\n", file.Version)
		if err != nil || filepath.Base(file.Path) != name {
			t.Fatalf("rename save: %+v %v", file, err)
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 || entries[0].Name() != name {
			t.Fatalf("old name or temporary file remains: %+v %v", entries, err)
		}
		data, err := os.ReadFile(file.Path)
		if err != nil || string(data) != "\ufeff修改后\r\n" {
			t.Fatalf("renamed content format: %q %v", data, err)
		}
		info, err := os.Stat(file.Path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("renamed permissions: %v %v", info, err)
		}
	}
	occupied := filepath.Join(root, "occupied.json")
	if err = os.WriteFile(occupied, []byte("do not replace"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"occupied.json", "directory", "../escaped.md", ""} {
		if _, err = s.SaveTextFileNamed(file.Path, name, "must not be committed", file.Version); err == nil {
			t.Fatalf("conflicting/invalid name accepted: %q", name)
		}
		original, readErr := s.ReadTextFile(file.Path)
		if readErr != nil || original.Version != file.Version {
			t.Fatalf("failed rename modified original: %+v %v", original, readErr)
		}
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != "do not replace" {
		t.Fatalf("collision replaced target: %q %v", data, err)
	}
	link := filepath.Join(root, "link.json")
	if err = os.Symlink(occupied, link); err == nil {
		if _, err = s.SaveTextFileNamed(file.Path, "link.json", "overwrite", file.Version); err == nil {
			t.Fatal("symlink collision accepted")
		}
	}
	if err = os.WriteFile(file.Path, []byte("external edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveTextFileNamed(file.Path, "external.md", "overwrite", file.Version); err == nil {
		t.Fatal("external edit renamed and overwritten")
	}
	if _, err = os.Stat(filepath.Join(root, "external.md")); !os.IsNotExist(err) {
		t.Fatalf("failed rename created destination: %v", err)
	}
}
