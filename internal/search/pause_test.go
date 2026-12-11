package search

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func waitScanState(t *testing.T, e *Engine, check func(State) bool) State {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		s := e.State()
		if check(s) {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("index state did not settle: %+v", e.State())
	return State{}
}

func TestStopScanningPersistsCacheAndContinuesChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	for _, name := range []string{"entry-old.txt", "entry-rename.txt", "nested/entry-keep.txt"} {
		writeTestFile(t, filepath.Join(path, name))
	}
	newEngine := func() *Engine {
		e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close(); e.Wait() })
		return e
	}
	e := newEngine()
	disablePresets(t, e)
	if err := e.Configure([]Root{{Path: path}}); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 4, "ready")
	if err := e.StopScanning(""); err != nil {
		t.Fatal(err)
	}
	if s := e.State(); !s.Stopped || s.Roots[0].Status != "stopped" || s.Roots[0].Scanning != nil {
		t.Fatalf("stop did not finish: %+v", s)
	}
	before := allResults(t, e, 1, Query{Text: "entry"})
	if before.Total != 3 || !before.Partial {
		t.Fatalf("cached results unavailable or pretending coverage is current: %+v", before)
	}
	if err := os.Remove(filepath.Join(path, "entry-old.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(path, "entry-rename.txt"), filepath.Join(path, "entry-renamed.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(path, "new", "entry-new.txt"))
	e.Refresh()
	e.Hint()
	if err := e.Rebuild(e.State().Roots[0].ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if s := e.TaskState(); s.Roots[0].Status != "stopped" || s.Roots[0].Batch != nil {
		t.Fatalf("stopped task restarted: %+v", s)
	}
	e.Close()
	e.Wait()
	e = newEngine()
	waitScanState(t, e, func(s State) bool {
		return len(s.Roots) == 1 && s.Roots[0].Status == "stopped" && s.Roots[0].Count == 4
	})
	if s := e.State(); !s.Stopped || len(s.ScanHistory) != 0 {
		t.Fatal("restarting lost stop preference or enumerated directories")
	}
	if p := allResults(t, e, 1, Query{Text: "entry"}); p.Total != 3 {
		t.Fatal("stopped restart lost committed index")
	}
	// Root configuration changes and skip updates cannot restart a global stop.
	extra := filepath.Join(dir, "extra")
	writeTestFile(t, filepath.Join(extra, "entry-extra.txt"))
	if err := e.Configure([]Root{{Path: path}, {Path: extra}}); err != nil {
		t.Fatal(err)
	}
	if err := e.SaveSkips(e.State().SkipConfiguration); err != nil {
		t.Fatal(err)
	}
	if s := e.State(); len(s.Roots) != 2 || s.Roots[1].Status != "stopped" || len(s.ScanHistory) != 0 {
		t.Fatalf("configuration restarted scanning: %+v", s.Roots)
	}
	if err := e.ContinueScanning(""); err != nil {
		t.Fatal(err)
	}
	waitScanState(t, e, func(s State) bool {
		if len(s.Roots) != 2 || s.Roots[0].Count != 5 || s.Roots[1].Count != 1 {
			return false
		}
		for _, r := range s.Roots {
			if r.Status != "ready" && r.Status != "partial" || r.Scanning != nil {
				return false
			}
		}
		return true
	})
	page := allResults(t, e, 2, Query{Text: "entry"})
	names := []string{}
	for _, hit := range page.Items {
		names = append(names, hit.Name)
	}
	if !reflect.DeepEqual(names, []string{"entry-extra.txt", "entry-keep.txt", "entry-new.txt", "entry-renamed.txt"}) {
		t.Fatalf("continued index missed stopped-period changes: %v", names)
	}
}

func TestStopScanningCancelsQueuedAndActiveWorkers(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "active"}[active], func(t *testing.T) {
			dir := t.TempDir()
			e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
			if err != nil {
				t.Fatal(err)
			}
			disablePresets(t, e)
			defer func() { e.Close(); e.Wait() }()
			roots := []Root{}
			for _, name := range []string{"a", "b", "c"} {
				path := filepath.Join(dir, name)
				writeTestFile(t, filepath.Join(path, "entry.txt"))
				roots = append(roots, Root{Path: path})
			}
			// Hold the only DB connection to block active passes, or both scan
			// slots to block queued workers without relying on disk speed.
			conn, err := e.store.db.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if !active {
				e.scanSlots <- struct{}{}
				e.scanSlots <- struct{}{}
			}
			if err := e.Configure(roots); err != nil {
				t.Fatal(err)
			}
			if active {
				waitScanState(t, e, func(State) bool { return len(e.TaskState().History) == 2 })
			}
			stopped := make(chan error, 1)
			go func() { stopped <- e.StopScanning("") }()
			waitScanState(t, e, func(s State) bool {
				for _, root := range s.Roots {
					if root.Status != "stopping" {
						return false
					}
				}
				return true
			})
			conn.Close()
			select {
			case err := <-stopped:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("stop left queued/active workers running")
			}
			for _, root := range e.TaskState().Roots {
				if root.Status != "stopped" || root.Batch != nil {
					t.Fatalf("worker still active: %+v", root)
				}
			}
			if !active {
				<-e.scanSlots
				<-e.scanSlots
			}
			if active {
				for _, batch := range e.TaskState().History {
					if batch.Status != "stopped" {
						t.Fatalf("manual stop recorded as failure: %+v", batch)
					}
				}
			}
		})
	}
}

func TestStopScanningSaveFailureAndConcurrentControls(t *testing.T) {
	dir := t.TempDir()
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	if err := os.Mkdir(e.scanPausePath(), 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(e.scanPausePath(), "block"))
	if err := e.StopScanning(""); err == nil || e.State().Stopped {
		t.Fatal("failed preference write changed runtime state")
	}
	if err := os.RemoveAll(e.scanPausePath()); err != nil {
		t.Fatal(err)
	}
	if err := e.StopScanning("missing"); err == nil {
		t.Fatal("accepted nonexistent root")
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Go(func() {
			if err := e.StopScanning(""); err != nil {
				t.Error(err)
			}
			if err := e.ContinueScanning(""); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := e.StopScanning(""); err != nil {
		t.Fatal(err)
	}
	if !e.State().Stopped || !e.TaskState().Stopped {
		t.Fatal("control state not published consistently")
	}
}

func TestStopScanningOneRootAndContinueSaveFailure(t *testing.T) {
	ready := func(status string) bool { return status == "ready" || status == "partial" }
	dir := t.TempDir()
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	paths := []string{filepath.Join(dir, "one"), filepath.Join(dir, "two")}
	for _, path := range paths {
		writeTestFile(t, filepath.Join(path, "entry.txt"))
	}
	if err := e.Configure([]Root{{Path: paths[0]}, {Path: paths[1]}}); err != nil {
		t.Fatal(err)
	}
	waitScanState(t, e, func(s State) bool {
		return len(s.Roots) == 2 && ready(s.Roots[0].Status) && ready(s.Roots[1].Status)
	})
	firstID := e.State().Roots[0].ID
	if err := e.StopScanning(firstID); err != nil {
		t.Fatal(err)
	}
	state := e.State()
	if state.Stopped || state.Roots[0].Status != "stopped" || !ready(state.Roots[1].Status) {
		t.Fatalf("per-root stop affected wrong scope: %+v", state)
	}
	if err := os.Remove(e.scanPausePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(e.scanPausePath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := e.ContinueScanning(firstID); err == nil {
		t.Fatal("continue succeeded despite preference save failure")
	}
	if s := e.State(); s.Roots[0].Status != "stopped" || !ready(s.Roots[1].Status) {
		t.Fatalf("failed continue changed runtime state: %+v", s.Roots)
	}
	if err := os.RemoveAll(e.scanPausePath()); err != nil {
		t.Fatal(err)
	}
	if err := e.ContinueScanning(firstID); err != nil {
		t.Fatal(err)
	}
	waitScanState(t, e, func(s State) bool {
		return ready(s.Roots[0].Status) && ready(s.Roots[1].Status) && s.Roots[0].Scanning == nil
	})
}

func TestScanPauseInvalidConfigurationStaysStopped(t *testing.T) {
	for _, data := range []string{"broken", "null"} {
		t.Run(data, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "roots.json")
			if err := os.WriteFile(config+".scan-state.json", []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			e, err := New(filepath.Join(dir, "cache"), config, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { e.Close(); e.Wait() }()
			if s := e.State(); !s.Stopped || s.ControlError == "" {
				t.Fatal("unreadable stop configuration silently restarted scanning")
			}
			if err := e.ContinueScanning(""); err != nil {
				t.Fatal(err)
			}
			if s := e.State(); s.Stopped || s.ControlError != "" {
				t.Fatal("explicit retry did not repair stop configuration")
			}
		})
	}
}
