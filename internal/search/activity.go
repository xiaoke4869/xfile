package search

import "strconv"

const maxBatchHistory = 50
const maxBatchPaths = 20

// ScanBatch describes one coalesced indexing pass, not individual file events.
type ScanBatch struct {
	ID          string   `json:"id"`
	RootID      string   `json:"rootID"`
	RootPath    string   `json:"rootPath"`
	Reason      string   `json:"reason"`
	Paths       []string `json:"paths"`
	ScopeCount  int      `json:"scopeCount"`
	Full        bool     `json:"full"`
	Path        string   `json:"path"`
	Started     int64    `json:"started"`
	Elapsed     int64    `json:"elapsed"`
	Finished    int64    `json:"finished"`
	Status      string   `json:"status"`
	Error       string   `json:"error"`
	Directories int      `json:"directories"`
	Files       int      `json:"files"`
	visible     bool
}

type TaskRoot struct {
	Root
	Status     string     `json:"status"`
	Mode       string     `json:"mode"`
	Count      int        `json:"count"`
	IssueCount int        `json:"issueCount"`
	Error      string     `json:"error"`
	Batch      *ScanBatch `json:"batch"`
}

type TaskState struct {
	Stopped bool          `json:"stopped"`
	Roots   []TaskRoot    `json:"roots"`
	History []ScanBatch   `json:"history"`
	Error   string        `json:"error"`
	Files   []IndexedFile `json:"files"`
}

func noticePriority(reason string) int {
	switch reason {
	case "changes":
		return 1
	case "configuration":
		return 2
	case "manual", "resume":
		return 3
	case "recovery":
		return 4
	}
	return 0
}

func cloneBatch(b *ScanBatch) *ScanBatch {
	if b == nil || !b.visible {
		return nil
	}
	copy := *b
	copy.Paths = append([]string{}, b.Paths...)
	if copy.Status == "running" {
		copy.Elapsed = max(0, nowMillis()-copy.Started)
	}
	return &copy
}

// TaskState avoids serializing directory history, skip rules and suggestions on
// every main-window update. Reading it does not create or start any indexing.
func (e *Engine) TaskState() TaskState {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := TaskState{Stopped: e.scanPause.All, Roots: make([]TaskRoot, 0, len(e.roots)), History: make([]ScanBatch, 0, len(e.batchHistory))}
	s.Files = append([]IndexedFile{}, e.indexedFiles...)
	for _, message := range []string{e.configError, e.storageError, e.skipConfigError, e.scanPauseError} {
		if message != "" {
			if s.Error != "" {
				s.Error += "\n"
			}
			s.Error += message
		}
	}
	for _, r := range e.roots {
		status := r.displayStatus()
		batch := cloneBatch(r.batch)
		if !r.paused && r.batch != nil && batch == nil && r.available {
			status = "ready" // A journal cursor check alone is not scanning.
			if r.issueCount > 0 || r.lastError != "" {
				status = "partial"
			}
		}
		s.Roots = append(s.Roots, TaskRoot{Root: r.Root, Status: status, Mode: r.mode, Count: r.count, IssueCount: r.issueCount, Error: r.lastError, Batch: batch})
	}
	for _, b := range e.batchHistory {
		s.History = append(s.History, *cloneBatch(b))
	}
	return s
}

func (e *Engine) beginBatch(r *rootIndex, reason string, dirty, direct []string, quiet bool) {
	e.mu.Lock()
	e.batchSequence++
	b := &ScanBatch{ID: strconv.FormatUint(e.batchSequence, 10), RootID: r.ID, RootPath: r.Path, Reason: reason, Path: r.Path, Started: nowMillis(), Status: "running"}
	setBatchScope(b, dirty, direct)
	r.batch = b
	r.timings = nil
	if !quiet {
		e.showBatchLocked(b)
	}
	e.mu.Unlock()
	e.signal()
}

func setBatchScope(b *ScanBatch, dirty, direct []string) {
	b.Full, b.ScopeCount = len(dirty)+len(direct) == 0, 0
	b.Paths = []string{}
	seen := map[string]bool{}
	for _, paths := range [][]string{dirty, direct} {
		for _, p := range paths {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			b.ScopeCount++
			if len(b.Paths) < maxBatchPaths {
				b.Paths = append(b.Paths, p)
			}
		}
	}
}

func (e *Engine) batchScope(r *rootIndex, dirty, direct []string) {
	e.mu.Lock()
	// Forward resolved changes from an already authorized NTFS journal.
	// Size discovery never launches a privileged helper of its own.
	if e.large != nil && r.mode == "ntfs-usn" && (len(dirty)+len(direct) > 0) {
		e.large.job.notices.enqueue(watchNotice{Paths: dirty, Direct: direct})
	}
	if r.batch != nil {
		setBatchScope(r.batch, dirty, direct)
		e.showBatchLocked(r.batch)
	}
	e.mu.Unlock()
	e.signal()
}

func (e *Engine) showBatchLocked(b *ScanBatch) {
	if b == nil || b.visible {
		return
	}
	b.visible = true
	e.batchHistory = append(e.batchHistory, b)
	// Keep running passes even when another root produces many short batches.
	for len(e.batchHistory) > maxBatchHistory {
		removed := false
		for i, old := range e.batchHistory {
			if old.Status != "running" {
				e.batchHistory = append(e.batchHistory[:i], e.batchHistory[i+1:]...)
				removed = true
				break
			}
		}
		if !removed {
			break
		}
	}
}

// Caller holds mu. An unchanged native poll is discarded unless work was shown.
func (e *Engine) finishBatchLocked(r *rootIndex, status, message string, unchanged bool) {
	b := r.batch
	if b == nil {
		return
	}
	if !unchanged && status != "cancelled" || status == "error" || status == "offline" {
		e.showBatchLocked(b)
	}
	b.Status, b.Error = status, message
	if status == "ready" || status == "catching_up" {
		b.Status = "succeeded"
	}
	b.Finished = nowMillis()
	b.Elapsed = max(0, b.Finished-b.Started)
	e.trimDirectoryTimingsLocked(r.timings)
	r.batch = nil
}
