package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"xfile/internal/core"
)

func rollbackFixture(t *testing.T) (*FileService, string, string, []string) {
	t.Helper()
	root, err := core.Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	for _, dir := range []string{source, target} {
		if err = os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{filepath.Join(source, "a.txt"), filepath.Join(source, "b.txt")}
	for _, path := range paths {
		if err = os.WriteFile(path, []byte("original "+filepath.Base(path)), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return &FileService{tasksPath: filepath.Join(root, "logs")}, source, target, paths
}
func latestRollbackTask(t *testing.T, s *FileService) core.Task {
	t.Helper()
	tasks, err := s.Tasks()
	if err != nil || len(tasks) == 0 {
		t.Fatalf("tasks: %v %v", tasks, err)
	}
	task, err := s.InspectTask(tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}
func assertRollbackContent(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != expected {
		t.Fatalf("%s: %q %v", path, data, err)
	}
}

func TestOperationRollbackRestoresRenameMoveAndPersists(t *testing.T) {
	for _, kind := range []string{"single", "batch", "move"} {
		t.Run(kind, func(t *testing.T) {
			s, _, target, paths := rollbackFixture(t)
			if kind == "single" {
				paths = paths[:1]
			}
			var err error
			if kind == "move" {
				_, err = s.TransferEntries(paths, target, true)
			} else {
				config := core.RenameConfig{Mode: "add", Text: "new-", Position: "before"}
				if kind == "single" {
					config = core.RenameConfig{Mode: "single", Name: "new-a.txt"}
				}
				_, err = s.RenameEntries(paths, config)
			}
			if err != nil {
				t.Fatal(err)
			}
			task := latestRollbackTask(t, s)
			if task.RollbackAvailable != len(paths) {
				t.Fatalf("not eligible: %+v", task)
			}
			// Restarting the service retains provenance and rollback capability.
			s = &FileService{tasksPath: s.tasksPath}
			preview, err := s.PreviewRollback(task.ID)
			if err != nil || len(preview.Items) != len(paths) {
				t.Fatalf("preview %+v %v", preview, err)
			}
			restored, err := s.RollbackOperation(task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if restored.Status != task.Status || restored.Moved != task.Moved || restored.Rollback.Completed != len(paths) || restored.Rollback.Status != "completed" {
				t.Fatalf("result lost: %+v", restored)
			}
			for _, path := range paths {
				assertRollbackContent(t, path, "original "+filepath.Base(path))
			}
			for _, item := range task.Items {
				if _, err = os.Lstat(item.Target); !os.IsNotExist(err) {
					t.Fatalf("target remains: %s %v", item.Target, err)
				}
			}
			if _, err = s.RollbackOperation(task.ID); err == nil {
				t.Fatal("duplicate rollback allowed")
			}
			if _, err = s.PreviewRollback(task.ID); err == nil {
				t.Fatal("completed preview allowed")
			}
			persisted := latestRollbackTask(t, s)
			if persisted.Status != "succeeded" || persisted.Rollback.Status != "completed" || persisted.RollbackAvailable != 0 {
				t.Fatalf("persistence: %+v", persisted)
			}
			export := t.TempDir()
			if err = s.exportReportFiles(persisted, export); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(export, "rollback.md")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOperationRollbackPreflightStopsAllAndRetry(t *testing.T) {
	for _, problem := range []string{"missing_parent", "conflict", "modified", "replaced", "missing_current", "linked_parent"} {
		t.Run(problem, func(t *testing.T) {
			s, source, target, paths := rollbackFixture(t)
			if _, err := s.TransferEntries(paths, target, true); err != nil {
				t.Fatal(err)
			}
			task := latestRollbackTask(t, s)
			// a is the last rollback item: every failure must be caught before b moves.
			current := task.Items[0].Target
			switch problem {
			case "missing_parent":
				if err := os.Remove(source); err != nil {
					t.Fatal(err)
				}
			case "conflict":
				if err := os.WriteFile(paths[0], []byte("do not overwrite"), 0644); err != nil {
					t.Fatal(err)
				}
			case "modified":
				if err := os.WriteFile(current, []byte("changed"), 0644); err != nil {
					t.Fatal(err)
				}
			case "replaced":
				info, _ := os.Stat(current)
				if err := os.Rename(current, current+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(current, []byte("original a.txt"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(current, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			case "missing_current":
				if err := os.Remove(current); err != nil {
					t.Fatal(err)
				}
			case "linked_parent":
				if err := os.Rename(source, source+"-elsewhere"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(source+"-elsewhere", source); err != nil {
					t.Skip(err)
				}
			}
			if _, err := s.PreviewRollback(task.ID); err == nil {
				t.Fatal("unsafe preview accepted")
			}
			failed, err := s.RollbackOperation(task.ID)
			if err == nil || failed.Rollback.Status != "interrupted" || failed.Rollback.Completed != 0 {
				t.Fatalf("unsafe rollback: %+v %v", failed, err)
			}
			assertRollbackContent(t, task.Items[1].Target, "original b.txt")
			if problem == "missing_parent" {
				if _, err = os.Stat(source); !os.IsNotExist(err) {
					t.Fatal("original directory was automatically created")
				}
				if err = os.Mkdir(source, 0755); err != nil {
					t.Fatal(err)
				}
				if _, err = s.RollbackOperation(task.ID); err != nil {
					t.Fatal(err)
				}
			}
			if problem == "conflict" {
				assertRollbackContent(t, paths[0], "do not overwrite")
				os.Remove(paths[0])
				if _, err = s.RollbackOperation(task.ID); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestOperationRollbackNestedRename(t *testing.T) {
	s, source, _, _ := rollbackFixture(t)
	sub := filepath.Join(source, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "child.txt")
	if err := os.WriteFile(file, []byte("nested"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameEntries([]string{source, sub, file}, core.RenameConfig{Mode: "add", Text: "-new", Position: "after"}); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	preview, err := s.PreviewRollback(task.ID)
	if err != nil || len(preview.Items) != 3 {
		t.Fatalf("nested preview: %+v %v", preview, err)
	}
	if preview.Items[0].Original != source || preview.Items[1].Original != sub || preview.Items[2].Original != file {
		t.Fatal(preview)
	}
	if _, err = s.RollbackOperation(task.ID); err != nil {
		t.Fatal(err)
	}
	assertRollbackContent(t, file, "nested")
}

func TestOperationRollbackCaseOnlyAndNoop(t *testing.T) {
	s, _, _, paths := rollbackFixture(t)
	if _, err := s.RenameEntries(paths[:1], core.RenameConfig{Mode: "single", Name: "A.txt"}); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	if _, err := s.RollbackOperation(task.ID); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(paths[0]))
	found := false
	for _, entry := range entries {
		if entry.Name() == "a.txt" {
			found = true
		}
	}
	if !found {
		t.Fatal("original casing was not restored")
	}
	if _, err := s.RenameEntries(paths[:1], core.RenameConfig{Mode: "single", Name: "a.txt"}); err != nil {
		t.Fatal(err)
	}
	task = latestRollbackTask(t, s)
	if task.RollbackAvailable != 0 {
		t.Fatal("noop eligible")
	}
}

func TestOperationRollbackLegacyAndUncertainRecordsAreBlocked(t *testing.T) {
	for _, state := range []string{"legacy", "in_progress", "needs_review", "copy", "protected"} {
		t.Run(state, func(t *testing.T) {
			s, _, target, paths := rollbackFixture(t)
			if _, err := s.TransferEntries(paths, target, true); err != nil {
				t.Fatal(err)
			}
			task := latestRollbackTask(t, s)
			switch state {
			case "legacy":
				for i := range task.Items {
					task.Items[i].Changed = false
					task.Items[i].Fingerprint = ""
					task.Items[i].Order = 0
				}
			case "in_progress", "needs_review":
				task.Items[0].RollbackState = state
				task.Rollback = &core.OperationRollback{Status: "running", Total: 2}
			case "copy":
				task.Operation = "copy"
			case "protected":
				task.Items[0].Source = filepath.Join(s.tasksPath, "forbidden")
			}
			if err := core.AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
				t.Fatal(err)
			}
			if _, err := s.PreviewRollback(task.ID); err == nil {
				t.Fatal("unsafe record preview accepted")
			}
			if _, err := s.RollbackOperation(task.ID); err == nil {
				t.Fatal("unsafe record executed")
			}
			assertRollbackContent(t, filepath.Join(target, "a.txt"), "original a.txt")
		})
	}
}

func TestOperationRollbackResumesOnlyRemainingAndPreservesOriginalResult(t *testing.T) {
	s, _, target, paths := rollbackFixture(t)
	if _, err := s.TransferEntries(paths, target, true); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	steps, err := core.CheckRollback(context.Background(), task.Items)
	if err != nil {
		t.Fatal(err)
	}
	first := steps[0]
	if _, err = core.MoveRollbackEntry(context.Background(), first.Current, first.Original, task.Items[first.Index].Fingerprint); err != nil {
		t.Fatal(err)
	}
	core.AdvanceRollback(task.Items, first)
	task.Rollback = &core.OperationRollback{Status: "running", Total: 2, Completed: 1, Started: time.Now()}
	if err = core.AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
		t.Fatal(err)
	}
	// A later edit of an already restored file must remain untouched on retry.
	if err = os.WriteFile(first.Original, []byte("restored then edited"), 0644); err != nil {
		t.Fatal(err)
	}
	s = &FileService{tasksPath: s.tasksPath}
	inspected := latestRollbackTask(t, s)
	if inspected.Rollback.Status != "interrupted" || inspected.RollbackAvailable != 1 {
		t.Fatalf("resume metadata: %+v", inspected)
	}
	preview, err := s.PreviewRollback(task.ID)
	if err != nil || len(preview.Items) != 1 || preview.Completed != 1 {
		t.Fatalf("resume preview: %+v %v", preview, err)
	}
	restored, err := s.RollbackOperation(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Rollback.Completed != 2 || restored.Status != "succeeded" || restored.Moved != 2 {
		t.Fatal(restored)
	}
	assertRollbackContent(t, first.Original, "restored then edited")
}

func TestOperationRollbackConcurrentGuardAndJournalFailure(t *testing.T) {
	s, _, target, paths := rollbackFixture(t)
	if _, err := s.TransferEntries(paths, target, true); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	s.fileOperationRunning = true
	if _, err := s.RollbackOperation(task.ID); err == nil {
		t.Fatal("concurrent rollback accepted")
	}
	if _, err := s.PreviewRollback(task.ID); err == nil {
		t.Fatal("busy preview accepted")
	}
	if err := s.DeleteTask(task.ID); err == nil {
		t.Fatal("busy deletion accepted")
	}
	s.fileOperationRunning = false
	// A directory at summary.json makes the first durable intent fail, before any file write.
	path := filepath.Join(task.Directory, "summary.json")
	backup, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RollbackOperation(task.ID); err == nil {
		t.Fatal("broken journal accepted")
	}
	for _, item := range task.Items {
		assertRollbackContent(t, item.Target, "original "+filepath.Base(item.Source))
	}
	os.Remove(path)
	if err = os.WriteFile(path, backup, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RollbackOperation(task.ID); err != nil {
		t.Fatal(err)
	}
}

func TestOperationRollbackOnlySuccessfulChanges(t *testing.T) {
	s, _, target, paths := rollbackFixture(t)
	// Simulate an independently failed entry while using real rename results for the success.
	result, err := s.fileOperation("rename", paths, "", func() (core.OperationResult, error) {
		changed, e := core.RenameEntries(paths[:1], core.RenameConfig{Mode: "single", Name: "changed.txt"})
		changed.Items = append(changed.Items, core.OperationItem{Source: paths[1], Error: "permission denied"})
		return changed, e
	})
	if err != nil || len(result.Items) != 2 {
		t.Fatal(result, err)
	}
	task := latestRollbackTask(t, s)
	if task.Status != "partial_failed" || task.RollbackAvailable != 1 {
		t.Fatal(task)
	}
	restored, err := s.RollbackOperation(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Status != "partial_failed" || restored.Moved != 1 || restored.Items[1].Error != "permission denied" {
		t.Fatal(restored)
	}
	for _, path := range paths {
		assertRollbackContent(t, path, "original "+filepath.Base(path))
	}
	if strings.Contains(restored.Error, "rollback") {
		t.Fatal("original error was overwritten")
	}
	_ = target
}

func TestOperationRollbackPermissionPreflight(t *testing.T) {
	s, source, target, paths := rollbackFixture(t)
	if _, err := s.TransferEntries(paths, target, true); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	if err := os.Chmod(source, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(source, 0755)
	probe, err := os.CreateTemp(source, "permission-probe-")
	if err == nil {
		probe.Close()
		os.Remove(probe.Name())
		t.Skip("current user can write to a mode 0500 directory")
	}
	if _, err = s.PreviewRollback(task.ID); err == nil {
		t.Fatal("read-only original parent passed preflight")
	}
	failed, err := s.RollbackOperation(task.ID)
	if err == nil || failed.Rollback.Completed != 0 {
		t.Fatal("permission failure changed files", failed, err)
	}
	for _, item := range task.Items {
		assertRollbackContent(t, item.Target, "original "+filepath.Base(item.Source))
	}
	if err = os.Chmod(source, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RollbackOperation(task.ID); err != nil {
		t.Fatal(err)
	}
}

func TestOperationRollbackCrashAfterFinalItemCheckpoint(t *testing.T) {
	s, _, target, paths := rollbackFixture(t)
	if _, err := s.TransferEntries(paths, target, true); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	steps, err := core.CheckRollback(context.Background(), task.Items)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if _, err = core.MoveRollbackEntry(context.Background(), step.Current, step.Original, task.Items[step.Index].Fingerprint); err != nil {
			t.Fatal(err)
		}
		core.AdvanceRollback(task.Items, step)
	}
	task.Rollback = &core.OperationRollback{Status: "running", Total: 2, Completed: 2, Started: time.Now()}
	if err = core.AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
		t.Fatal(err)
	}
	s = &FileService{tasksPath: s.tasksPath}
	persisted := latestRollbackTask(t, s)
	if persisted.Rollback.Status != "completed" || persisted.RollbackAvailable != 0 {
		t.Fatalf("final checkpoint not recognized: %+v", persisted)
	}
	if _, err = s.RollbackOperation(task.ID); err == nil {
		t.Fatal("completed checkpoint was rerun")
	}
	for _, path := range paths {
		assertRollbackContent(t, path, "original "+filepath.Base(path))
	}
}

func TestOperationRollbackRequiresWritableJournalBeforeChanges(t *testing.T) {
	s, _, target, paths := rollbackFixture(t)
	if _, err := s.TransferEntries(paths, target, true); err != nil {
		t.Fatal(err)
	}
	task := latestRollbackTask(t, s)
	if err := os.Chmod(task.Directory, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(task.Directory, 0700)
	probe, err := os.CreateTemp(task.Directory, "permission-probe-")
	if err == nil {
		probe.Close()
		os.Remove(probe.Name())
		t.Skip("current user can write to a mode 0500 directory")
	}
	failed, err := s.RollbackOperation(task.ID)
	if err == nil || failed.Rollback == nil || failed.Rollback.Completed != 0 || failed.Rollback.Status == "running" {
		t.Fatalf("journal failure not safe: %+v %v", failed, err)
	}
	for _, item := range task.Items {
		assertRollbackContent(t, item.Target, "original "+filepath.Base(item.Source))
	}
	if err = os.Chmod(task.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RollbackOperation(task.ID); err != nil {
		t.Fatal(err)
	}
}
