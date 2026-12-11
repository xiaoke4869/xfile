package search

import (
	"context"
	"path/filepath"
	"strconv"
	"time"
)

const maxScanHistory = 500

// Reading costs are kept separately from the bounded recent activity list.
// One map belongs to one root's scan pass; completed passes retain only paths
// still represented by recent activity. All access is protected by Engine.mu.
type scanTimings struct {
	rootID, rootPath, batchID string
	elapsed                   map[string]int64
	active                    map[*ScanRecord][]string
}

func directoryAncestors(root, path string) []string {
	if !within(root, path) {
		return nil
	}
	paths := []string{path}
	for path != root {
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
		paths = append(paths, path)
	}
	return paths
}

func (e *Engine) directoryTimingsLocked() []DirectoryTiming {
	type key struct {
		timings *scanTimings
		path    string
	}
	seen := map[key]bool{}
	out := []DirectoryTiming{}
	now := nowMillis()
	for _, record := range e.scanHistory {
		t := record.timings
		if t == nil {
			continue
		}
		for _, path := range directoryAncestors(t.rootPath, record.Path) {
			k := key{t, path}
			if seen[k] {
				continue
			}
			seen[k] = true
			elapsed := t.elapsed[path]
			for active, ancestors := range t.active {
				for _, ancestor := range ancestors {
					if ancestor == path {
						value := active.Elapsed
						if active.Status == "reading" {
							value = max(0, now-active.Started)
						}
						elapsed += value
						break
					}
				}
			}
			out = append(out, DirectoryTiming{RootID: t.rootID, BatchID: t.batchID, Path: path, Elapsed: elapsed})
		}
	}
	return out
}

func (e *Engine) trimDirectoryTimingsLocked(t *scanTimings) {
	if t == nil {
		return
	}
	keep := map[string]int64{}
	for _, record := range e.scanHistory {
		if record.timings != t {
			continue
		}
		for _, path := range directoryAncestors(t.rootPath, record.Path) {
			keep[path] = t.elapsed[path]
		}
	}
	t.elapsed = keep
}

type scanControlKey struct{}
type scanControl struct {
	skip         func(string) bool
	begin        func(string) (context.Context, func(int, int), func())
	scope        func([]string, []string)
	store        *indexStore
	rootID       string
	complete     map[string]bool
	changedFiles map[string]bool
	indexedFiles []string
}

func (e *Engine) beginDirectory(ctx context.Context, r *rootIndex, p string) (context.Context, func(int, int), func()) {
	child, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.scanSequence++
	record := &ScanRecord{ScanProgress: ScanProgress{Path: p, Started: nowMillis()}, ID: strconv.FormatUint(e.scanSequence, 10), RootID: r.ID, Status: "reading"}
	if r.timings == nil {
		id := record.ID
		if r.batch != nil {
			id = r.batch.ID
		}
		r.timings = &scanTimings{rootID: r.ID, rootPath: r.Path, batchID: id, elapsed: map[string]int64{}, active: map[*ScanRecord][]string{}}
	}
	timings := r.timings
	record.BatchID, record.timings = timings.batchID, timings
	ancestors := directoryAncestors(r.Path, p)
	timings.active[record] = ancestors
	progress := &record.ScanProgress
	// ponytail: keep recent activity bounded; full audit history would need storage and paging.
	if len(e.scanHistory) >= maxScanHistory {
		for i, old := range e.scanHistory {
			if old.Status != "reading" {
				e.scanHistory = append(e.scanHistory[:i], e.scanHistory[i+1:]...)
				break
			}
		}
	}
	e.scanHistory = append(e.scanHistory, record)
	r.scanning = progress
	r.readCancel = cancel
	batch := r.batch
	if batch != nil {
		e.showBatchLocked(batch)
		batch.Path = p
		batch.Directories++
	}
	if e.isSkipped(p) {
		cancel()
	}
	e.mu.Unlock()
	e.signal()
	last := time.Now()
	directories, files := 0, 0
	reportedFiles := 0
	reportBatch := func() {
		if batch != nil {
			batch.Files += files - reportedFiles
			reportedFiles = files
		}
	}
	report := func(dirs, observedFiles int) {
		directories = dirs
		// Final counts are captured even for directories read between two notifications.
		// The callback is called serially by the directory reader.
		files = observedFiles
		if time.Since(last) < 100*time.Millisecond {
			return
		}
		last = time.Now()
		e.mu.Lock()
		reportBatch()
		if r.scanning == progress {
			progress.Directories = dirs
			progress.Files = files
		}
		e.mu.Unlock()
		e.signal()
	}
	finished := false
	finish := func() {
		e.mu.Lock()
		if finished {
			e.mu.Unlock()
			return
		}
		finished = true
		reportBatch()
		if record.Status == "reading" {
			record.Elapsed = max(0, nowMillis()-record.Started)
			record.Status = "finished"
			if child.Err() != nil {
				record.Status = "cancelled"
			}
			if e.isSkipped(p) {
				record.Status = "skipped"
			}
		}
		progress.Directories, progress.Files = directories, files
		for _, ancestor := range ancestors {
			timings.elapsed[ancestor] += record.Elapsed
		}
		delete(timings.active, record)
		if r.scanning == progress {
			r.scanning = nil
			r.readCancel = nil
		}
		e.mu.Unlock()
		cancel()
		e.signal()
	}
	return child, report, finish
}
