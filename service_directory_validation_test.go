package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xfile/internal/core"
)

func TestValidateDirectoryDoesNotCreateOrAcceptFiles(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{}
	dir := filepath.Join(root, "empty")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ValidateDirectory("  " + dir + "  "); err != nil || got != dir {
		t.Fatalf("valid directory: %q %v", got, err)
	}
	for _, path := range []string{"", "relative", file} {
		if _, err := s.ValidateDirectory(path); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
	missing := filepath.Join(root, "missing", "child")
	if _, err := s.ValidateDirectory(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("validation created a directory")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(dir, link); err == nil {
		if _, err := s.ValidateDirectory(link); err == nil {
			t.Fatal("accepted symlink")
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatal("validation changed file contents")
	}
	denied := filepath.Join(root, "denied")
	if err := os.Mkdir(denied, 0000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(denied, 0700)
	if opened, err := os.Open(denied); err != nil {
		if _, err := s.ValidateDirectory(denied); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("permission error: %v", err)
		}
	} else {
		opened.Close()
		t.Log("permission assertion skipped: runner can open mode 000 directories")
	}
}
func TestValidateTargetDirectoryDoesNotCreateOrAcceptInvalidPaths(t *testing.T) {
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &FileService{}
	missing := filepath.Join(root, "missing", "child")
	for _, path := range []string{root, missing} {
		if got, err := s.ValidateTargetDirectory("  " + path + "  "); err != nil || got != path {
			t.Fatalf("target %q: %q %v", path, got, err)
		}
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("validation created target parents")
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "relative", file, filepath.Join(file, "child")} {
		if _, err := s.ValidateTargetDirectory(path); err == nil {
			t.Fatalf("accepted invalid target %q", path)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err == nil {
		for _, path := range []string{link, filepath.Join(link, "missing"), filepath.Join(link, "missing", "child")} {
			if _, err := s.ValidateTargetDirectory(path); err == nil {
				t.Fatalf("accepted target through link %q", path)
			}
		}
	}
	denied := filepath.Join(root, "denied")
	if err := os.Mkdir(denied, 0000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(denied, 0700)
	if opened, err := os.Open(denied); err != nil {
		if _, err := s.ValidateTargetDirectory(filepath.Join(denied, "new", "child")); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("permission error: %v", err)
		}
	} else {
		opened.Close()
		t.Log("permission assertion skipped: runner can open mode 000 directories")
	}
}

type targetDirectoryWindow struct {
	application.Window
	name string
}

func (w targetDirectoryWindow) Name() string { return w.name }
func (w targetDirectoryWindow) ID() uint     { return 1 }

func TestFeatureTargetsCreatedOnlyOnExecution(t *testing.T) {
	for _, kind := range []string{"archive", "merge", "extract"} {
		for _, existing := range []bool{false, true} {
			name := kind + "/missing"
			if existing {
				name = kind + "/existing"
			}
			t.Run(name, func(t *testing.T) {
				root, err := core.Canonical(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				source, target := filepath.Join(root, "source"), filepath.Join(root, "new", "nested", "target")
				if err := os.Mkdir(source, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(source, "a.txt"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
				if existing {
					if err := os.MkdirAll(target, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("existing"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				windowName := "feature-" + kind
				s := &FileService{tasksPath: filepath.Join(root, "logs"), windowIDs: map[string]uint{windowName: 1}}
				ctx := context.WithValue(context.Background(), application.WindowKey, targetDirectoryWindow{name: windowName})
				var previewID string
				archive := core.ArchiveConfig{Source: source, Target: target, Primary: "size", DateGranularity: "month", Duplicate: "suffix"}
				if kind == "archive" {
					plan, err := s.PreviewArchiveWithRevision(ctx, archive, 1)
					if err != nil || len(plan.Files) != 1 || len(plan.Issues) != 0 {
						t.Fatalf("preview: %+v %v", plan, err)
					}
					previewID = plan.ID
				} else {
					plan, err := s.WindowPreview(ctx, core.Config{Sources: []core.Source{{Path: source}}, Target: target, Mode: kind}, 1, true)
					if err != nil || plan.FileCount != 1 || len(plan.Issues) != 0 {
						t.Fatalf("preview: %+v %v", plan, err)
					}
					previewID = plan.ID
				}
				if !existing {
					if _, err := os.Stat(filepath.Join(root, "new")); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("preview created target parents")
					}
				}
				if _, err := os.Stat(s.tasksPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("preview created task logs")
				}
				if kind == "archive" {
					if _, err := s.WindowStartArchive(ctx, archive, previewID); err != nil {
						t.Fatal(err)
					}
				} else {
					if _, err := s.WindowStart(ctx, previewID, 1); err != nil {
						t.Fatal(err)
					}
				}
				deadline := time.Now().Add(10 * time.Second)
				for s.WindowState().Running && time.Now().Before(deadline) {
					time.Sleep(10 * time.Millisecond)
				}
				state := s.WindowState()
				if state.Running || state.Task.Status != "succeeded" || state.Task.Moved != 1 {
					t.Fatalf("execution: %+v", state)
				}
				destination := filepath.Join(target, "a.txt")
				if kind == "archive" {
					destination = filepath.Join(target, "小于1MiB", "a.txt")
				}
				if kind == "merge" {
					destination = filepath.Join(target, "source", "a.txt")
				}
				if data, err := os.ReadFile(destination); err != nil || string(data) != "keep" {
					t.Fatalf("target: %q %v", data, err)
				}
				if _, err := os.Stat(filepath.Join(source, "a.txt")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("source not moved")
				}
				if existing {
					if data, err := os.ReadFile(filepath.Join(target, "existing.txt")); err != nil || string(data) != "existing" {
						t.Fatal("existing target file changed")
					}
				}
			})
		}
	}
}
