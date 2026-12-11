package search

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
)

type scanPauseConfig struct {
	All   bool     `json:"all"`
	Roots []string `json:"roots"`
}

func (c scanPauseConfig) contains(id string) bool { return c.All || slices.Contains(c.Roots, id) }
func (e *Engine) scanPausePath() string           { return e.config + ".scan-state.json" }

func (e *Engine) loadScanPause() {
	data, err := os.ReadFile(e.scanPausePath())
	if os.IsNotExist(err) {
		return
	}
	if err == nil {
		if len(data) > 64<<10 {
			err = errors.New("扫描状态配置过大")
		} else {
			if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
				err = errors.New("扫描状态配置为空")
			} else {
				err = json.Unmarshal(data, &e.scanPause)
			}
		}
	}
	if err != nil {
		// An unreadable stop preference must never silently start scanning.
		e.scanPause = scanPauseConfig{All: true}
		e.scanPauseError = "无法读取扫描状态，请点击继续扫描重试：" + err.Error()
	}
}

// Caller holds Engine.mu. Actual worker shutdown may still be in progress.
func (r *rootIndex) displayStatus() string {
	if r.paused && r.status != "stopped" {
		return "stopping"
	}
	return r.status
}

// Caller holds Engine.mu and serializes root replacement with configureMu.
func (e *Engine) startRootLocked(r, previous *rootIndex, continuing bool) {
	ctx, cancel := context.WithCancel(e.ctx)
	r.cancel, r.done = cancel, make(chan struct{})
	done, paused := r.done, r.paused
	if paused {
		r.status = "stopped"
	}
	e.workers.Add(1)
	go func() {
		defer e.workers.Done()
		defer close(done)
		if previous != nil && previous.done != nil {
			select {
			case <-previous.done:
			case <-ctx.Done():
				return
			}
		}
		if !paused {
			e.indexRoot(ctx, r, continuing)
		}
		e.mu.Lock()
		stopped := r.paused
		e.mu.Unlock()
		if stopped {
			e.loadStoppedIndex(e.ctx, r)
		}
	}()
}

// Restore only committed listings: no filesystem enumeration or watcher starts.
func (e *Engine) loadStoppedIndex(ctx context.Context, r *rootIndex) {
	tree, _, err := e.store.load(ctx, r.Root)
	if err == nil {
		err = e.publishCached(ctx, r, tree)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		r.lastError = "读取已保存索引失败：" + err.Error()
	}
	r.scanning, r.readCancel = nil, nil
	r.status = "stopped"
	e.signal()
}

// An empty ID controls all roots, including future roots while globally stopped.
func (e *Engine) StopScanning(id string) error     { return e.setScanning(id, false) }
func (e *Engine) ContinueScanning(id string) error { return e.setScanning(id, true) }

func (e *Engine) setScanning(id string, running bool) error {
	e.configureMu.Lock()
	defer e.configureMu.Unlock()
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrCancelled
	}
	selected := []*rootIndex{}
	next := scanPauseConfig{All: e.scanPause.All, Roots: append([]string{}, e.scanPause.Roots...)}
	for _, r := range e.roots {
		if id == "" || r.ID == id {
			selected = append(selected, r)
		}
		// Turning off the global preference must keep other roots stopped.
		if e.scanPause.All && !slices.Contains(next.Roots, r.ID) {
			next.Roots = append(next.Roots, r.ID)
		}
	}
	if id != "" && len(selected) == 0 {
		e.mu.Unlock()
		return errors.New("索引范围不存在")
	}
	if id == "" {
		next.All, next.Roots = !running, []string{}
	} else if running {
		next.All = false
		next.Roots = slices.DeleteFunc(next.Roots, func(value string) bool { return value == id })
	} else if !slices.Contains(next.Roots, id) {
		next.Roots = append(next.Roots, id)
	}
	e.mu.Unlock()
	if err := saveConfig(e.scanPausePath(), next); err != nil {
		return fmt.Errorf("保存扫描状态失败：%w", err)
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrCancelled
	}
	e.scanPause, e.scanPauseError = next, ""
	affected := []*rootIndex{}
	for _, r := range selected {
		if r.paused == !running {
			continue
		}
		affected = append(affected, r)
		if !running {
			r.paused, r.status = true, "stopping"
			r.cancel()
		}
	}
	e.mu.Unlock()
	e.signal()
	for _, r := range affected {
		select {
		case <-r.done:
		case <-e.ctx.Done():
			return ErrCancelled
		}
	}
	if running {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.closed {
			return ErrCancelled
		}
		for _, r := range affected {
			r.paused, r.status = false, "building"
			// A completed listing can have changed while stopped, including on
			// platforms without durable notifications. Resume the frontier first,
			// then request reconciliation; no committed directory is discarded.
			r.dirty = make(chan watchNotice, 64)
			r.enqueue(watchNotice{Full: true, Reason: "resume"})
			e.startRootLocked(r, nil, true)
		}
		e.signal()
	}
	return nil
}
