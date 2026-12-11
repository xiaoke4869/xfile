package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
	"xfile/internal/core"
)

// A revision also cancels a request that arrives after its cancellation message.
func (s *FileService) PreviewArchiveWithRevision(ctx context.Context, c core.ArchiveConfig, revision int64) (core.ArchivePlan, error) {
	s.mu.Lock()
	if revision <= s.archivePreviewRevision || s.fileOperationRunning || s.taskRunning {
		s.mu.Unlock()
		return core.ArchivePlan{}, context.Canceled
	}
	if s.archivePreviewCancel != nil {
		s.archivePreviewCancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	s.archivePreviewCancel, s.archivePreviewRevision = cancel, revision
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.archivePreviewRevision == revision {
			s.archivePreviewCancel = nil
		}
		s.mu.Unlock()
	}()
	if err := s.validateExistingDirectories(c.Source); err != nil {
		return core.ArchivePlan{}, err
	}
	if _, err := s.ValidateTargetDirectory(c.Target); err != nil {
		return core.ArchivePlan{}, err
	}
	return s.PreviewArchive(ctx, c)
}

func (s *FileService) CancelArchivePreview(revision int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision < s.archivePreviewRevision {
		return
	}
	s.archivePreviewRevision = revision
	if s.archivePreviewCancel != nil {
		s.archivePreviewCancel()
		s.archivePreviewCancel = nil
	}
}

func (s *FileService) PreviewArchive(ctx context.Context, c core.ArchiveConfig) (core.ArchivePlan, error) {
	ctx, cancel := context.WithTimeout(ctx, core.ArchiveScanTimeout)
	defer cancel()
	journal, err := core.Canonical(s.tasksPath)
	if err != nil {
		return core.ArchivePlan{}, err
	}
	for _, raw := range []string{c.Source, c.Target} {
		p, err := core.Canonical(raw)
		if err != nil {
			return core.ArchivePlan{}, err
		}
		if core.PathsOverlap(p, journal) {
			return core.ArchivePlan{}, errors.New("归档来源和目标不能位于或包含 XFile 任务日志目录")
		}
	}
	if c.Primary == "type" || c.Secondary == "type" {
		rules, err := s.ArchiveTypeRules()
		if err != nil {
			return core.ArchivePlan{}, err
		}
		c.TypeRules = &rules
	} else {
		c.TypeRules = nil
	}
	return core.BuildArchivePlan(ctx, c)
}

func (s *FileService) StartArchive(c core.ArchiveConfig, previewID string) (core.Task, error) {
	if err := s.beginFileOperation(); err != nil {
		return core.Task{}, err
	}
	started := false
	defer func() {
		if !started {
			s.finishFileOperation()
		}
	}()
	if err := s.validateExistingDirectories(c.Source); err != nil {
		return core.Task{}, err
	}
	if _, err := s.ValidateTargetDirectory(c.Target); err != nil {
		return core.Task{}, err
	}
	p, err := s.PreviewArchive(context.Background(), c)
	if err != nil {
		return core.Task{}, err
	}
	if previewID == "" || p.ID != previewID || len(p.Issues) > 0 || len(p.Files) == 0 {
		return core.Task{}, errors.New("归档计划已变化或包含问题，请重新预览")
	}
	task := core.NewArchiveTask(p, filepath.Join(s.tasksPath, time.Now().Format("20060102-150405.000000000")))
	if err = os.MkdirAll(s.tasksPath, 0700); err != nil {
		return core.Task{}, err
	}
	if err = os.Mkdir(task.Directory, 0700); err != nil {
		return core.Task{}, err
	}
	if err = core.AtomicJSON(filepath.Join(task.Directory, "plan.json"), p); err != nil {
		return core.Task{}, err
	}
	if err = core.AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
		return core.Task{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.taskCancel = cancel
	s.fileOperationID = task.ID
	s.mu.Unlock()
	s.publishFileTask(task)
	started = true
	go func() {
		defer cancel()
		final := core.RunArchive(ctx, p, task, s.publishFileTask)
		s.recordTaskErrors(final)
		s.mu.Lock()
		s.taskCancel = nil
		s.mu.Unlock()
		s.finishFileOperation()
	}()
	reply := task
	reply.Items = nil
	reply.States = nil
	return reply, nil
}

func (s *FileService) ArchiveTask(id string) (core.Task, error) {
	s.mu.Lock()
	if s.fileTask.ID == id && s.fileTask.Operation == "archive" {
		task := s.fileTask
		s.mu.Unlock()
		return task, nil
	}
	s.mu.Unlock()
	return s.readTask(id)
}
