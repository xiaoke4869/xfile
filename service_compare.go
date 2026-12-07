package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
	"xfile/internal/core"
)

// Caller holds mu. Every write invalidates all read-only plans, including late results.
func (s *FileService) invalidatePreviewsLocked() {
	for _, state := range s.mergePreviews {
		state.invalidate()
	}
	if s.previewCancel != nil {
		s.previewCancel()
		s.previewCancel = nil
	}
	if s.archivePreviewCancel != nil {
		s.archivePreviewCancel()
		s.archivePreviewCancel = nil
	}
	if s.comparePreviewCancel != nil {
		s.comparePreviewCancel()
		s.comparePreviewCancel = nil
	}
	s.comparePlan = nil
	s.plan = nil
	s.scan = nil
	s.targetEntries = nil
	s.scanKey = ""
	s.targetKey = ""
}

func (s *FileService) PreviewCompare(ctx context.Context, c core.CompareConfig, revision int64) (core.ComparePlan, error) {
	s.mu.Lock()
	if revision <= s.compareRevision || s.fileOperationRunning || s.taskRunning {
		s.mu.Unlock()
		return core.ComparePlan{}, context.Canceled
	}
	if s.comparePreviewCancel != nil {
		s.comparePreviewCancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	s.comparePreviewCancel = cancel
	s.compareRevision = revision
	s.comparePlan = nil
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.compareRevision == revision {
			s.comparePreviewCancel = nil
		}
		s.mu.Unlock()
	}()
	journal, err := core.Canonical(s.tasksPath)
	if err != nil {
		return core.ComparePlan{}, err
	}
	for _, raw := range []string{c.Left, c.Right} {
		path, e := core.Canonical(raw)
		if e != nil {
			return core.ComparePlan{}, e
		}
		if core.PathsOverlap(path, journal) {
			return core.ComparePlan{}, errors.New("对比目录不能位于或包含 XFile 任务日志目录")
		}
	}
	plan, err := core.BuildComparePlan(ctx, c, func(progress core.CompareProgress) {
		if s.app != nil {
			progress.Revision = revision
			s.app.Event.Emit("xfile:compare-preview", progress)
		}
	})
	if err != nil {
		return core.ComparePlan{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision != s.compareRevision || ctx.Err() != nil || s.fileOperationRunning || s.taskRunning {
		return core.ComparePlan{}, context.Canceled
	}
	plan.Revision = revision
	if len(plan.Issues) == 0 {
		s.comparePlan = plan
	} else {
		plan.ID = ""
	}
	reply := *plan
	reply.Actions = nil
	return reply, nil
}

func (s *FileService) CancelComparePreview(revision int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision < s.compareRevision {
		return
	}
	s.compareRevision = revision
	s.comparePlan = nil
	if s.comparePreviewCancel != nil {
		s.comparePreviewCancel()
		s.comparePreviewCancel = nil
	}
}

func (s *FileService) StartCompare(id string, revision int64) (core.Task, error) {
	s.mu.Lock()
	p := s.comparePlan
	if s.taskRunning || s.fileOperationRunning {
		s.mu.Unlock()
		return core.Task{}, errors.New("请等待当前文件操作结束")
	}
	if p == nil || id == "" || p.ID != id || p.Revision != revision || revision != s.compareRevision || len(p.Issues) > 0 || len(p.Actions) == 0 {
		s.mu.Unlock()
		return core.Task{}, errors.New("对比计划已失效或没有可执行项目，请刷新对比")
	}
	s.fileOperationRunning = true
	s.invalidatePreviewsLocked()
	t := core.NewCompareTask(p, filepath.Join(s.tasksPath, time.Now().Format("20060102-150405.000000000")))
	s.fileOperationID = t.ID
	ctx, cancel := context.WithCancel(context.Background())
	s.taskCancel = cancel
	s.mu.Unlock()
	started := false
	defer func() {
		if !started {
			cancel()
			s.mu.Lock()
			s.taskCancel = nil
			s.mu.Unlock()
			s.finishFileOperation()
		}
	}()
	if err := os.MkdirAll(s.tasksPath, 0700); err != nil {
		return core.Task{}, err
	}
	if err := os.Mkdir(t.Directory, 0700); err != nil {
		return core.Task{}, err
	}
	if err := core.AtomicJSON(filepath.Join(t.Directory, "plan.json"), p); err != nil {
		return core.Task{}, err
	}
	if err := core.AtomicJSON(filepath.Join(t.Directory, "summary.json"), t); err != nil {
		return core.Task{}, err
	}
	publish := func(task core.Task) { task.Items = nil; task.States = nil; s.publishFileTask(task) }
	publish(t)
	started = true
	go func() {
		defer cancel()
		final := core.RunCompare(ctx, p, t, publish)
		s.recordTaskErrors(final)
		s.mu.Lock()
		s.taskCancel = nil
		s.mu.Unlock()
		s.finishFileOperation()
	}()
	reply := t
	reply.Items = nil
	reply.States = nil
	return reply, nil
}

// Keep the final summary available after finishFileOperation releases the write slot.
func (s *FileService) CompareTask(id string) (core.Task, error) {
	s.mu.Lock()
	if s.fileTask.ID == id && s.fileTask.Operation == "compare_merge" {
		task := s.fileTask
		s.mu.Unlock()
		return task, nil
	}
	s.mu.Unlock()
	return s.readTask(id)
}
