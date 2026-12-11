package search

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func timingValue(t *testing.T, state State, rootID, batchID, path string) int64 {
	t.Helper()
	for _, timing := range state.ScanTimings {
		if timing.RootID == rootID && timing.BatchID == batchID && timing.Path == path {
			return timing.Elapsed
		}
	}
	t.Fatalf("missing timing for %s / %s / %s", rootID, batchID, path)
	return 0
}

func TestDirectoryTotalsSurviveHistoryAndResetByPass(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	r := &rootIndex{Root: Root{ID: "root", Path: root}}
	other := &rootIndex{Root: Root{ID: "other", Path: root}}
	e := &Engine{roots: []*rootIndex{r, other}}
	e.beginBatch(r, "initial", nil, nil, false)
	first := r.batch.ID
	var total int64
	branch := filepath.Join(root, "branch")
	var branchTotal int64
	for i := 0; i < maxScanHistory+12; i++ {
		path := root
		if i > 0 {
			path = filepath.Join(branch, fmt.Sprint(i))
		}
		_, _, finish := e.beginDirectory(context.Background(), r, path)
		record := e.scanHistory[len(e.scanHistory)-1]
		record.Started -= 1000
		finish()
		total += record.Elapsed
		if i > 0 {
			branchTotal += record.Elapsed
		}
		finish() // A repeated cleanup must not charge the read twice.
	}
	state := e.State()
	if len(state.ScanHistory) != maxScanHistory {
		t.Fatalf("history no longer bounded: %d", len(state.ScanHistory))
	}
	if got := timingValue(t, state, r.ID, first, root); got != total {
		t.Fatalf("root lost evicted reads: %d != %d", got, total)
	}
	if got := timingValue(t, state, r.ID, first, branch); got != branchTotal {
		t.Fatalf("branch lost evicted reads: %d != %d", got, branchTotal)
	}
	// The same path may be read again during native fallback within one pass.
	path := filepath.Join(branch, "511")
	previous := timingValue(t, state, r.ID, first, path)
	_, _, finish := e.beginDirectory(context.Background(), r, path)
	record := e.scanHistory[len(e.scanHistory)-1]
	record.Started -= 2000
	live := e.State()
	if timingValue(t, live, r.ID, first, path) < previous+2000 {
		t.Fatal("active read not included in total")
	}
	finish()
	total += record.Elapsed
	if got := timingValue(t, e.State(), r.ID, first, path); got != previous+record.Elapsed {
		t.Fatal("repeat read replaced earlier cost")
	}
	e.mu.Lock()
	e.finishBatchLocked(r, "ready", "", false)
	e.mu.Unlock()
	if len(r.timings.elapsed) > maxScanHistory+2 {
		t.Fatalf("finished pass retained invisible timing paths: %d", len(r.timings.elapsed))
	}
	frozen := timingValue(t, e.State(), r.ID, first, root)
	if frozen != total {
		t.Fatal("completion changed aggregate")
	}
	// A no-work journal check does not alter old values, nor inherit them.
	e.beginBatch(r, "changes", []string{""}, nil, true)
	e.mu.Lock()
	e.finishBatchLocked(r, "ready", "", true)
	e.mu.Unlock()
	if timingValue(t, e.State(), r.ID, first, root) != frozen {
		t.Fatal("idle poll changed finished total")
	}
	e.beginBatch(r, "manual", nil, nil, false)
	second := r.batch.ID
	_, _, finish = e.beginDirectory(context.Background(), r, path)
	record = e.scanHistory[len(e.scanHistory)-1]
	record.Started -= 3000
	finish()
	state = e.State()
	if got := timingValue(t, state, r.ID, second, root); got != record.Elapsed {
		t.Fatalf("new pass inherited old total: %d", got)
	}
	if timingValue(t, state, r.ID, first, root) != frozen {
		t.Fatal("new pass mutated previous pass")
	}
	e.beginBatch(other, "initial", nil, nil, false)
	_, _, finish = e.beginDirectory(context.Background(), other, path)
	otherRecord := e.scanHistory[len(e.scanHistory)-1]
	otherRecord.Started -= 4000
	finish()
	if got := timingValue(t, e.State(), other.ID, other.batch.ID, root); got != otherRecord.Elapsed {
		t.Fatal("overlapping roots shared costs")
	}
	state.ScanTimings[0].Elapsed = -1
	if timingValue(t, e.State(), r.ID, second, root) != record.Elapsed {
		t.Fatal("snapshot mutated internal totals")
	}
}

func TestDirectoryTotalFreezesAtSkip(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	r := &rootIndex{Root: Root{ID: "root", Path: root}}
	e := &Engine{roots: []*rootIndex{r}}
	e.beginBatch(r, "initial", nil, nil, false)
	path := filepath.Join(root, "skipped")
	_, _, finish := e.beginDirectory(context.Background(), r, path)
	record := e.scanHistory[0]
	record.Started -= 1000
	// saveSkips freezes the active record before cancelling its OS read.
	record.Status, record.Elapsed = "skipped", 750
	if got := timingValue(t, e.State(), r.ID, r.batch.ID, root); got != 750 {
		t.Fatalf("skip continued accruing: %d", got)
	}
	finish()
	finish()
	if got := timingValue(t, e.State(), r.ID, r.batch.ID, path); got != 750 {
		t.Fatalf("skip cleanup double counted: %d", got)
	}
}
