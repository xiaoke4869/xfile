package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"xfile/internal/core"
)

func (s *FileService) rollbackTask(id string) (core.Task, error) {
	task, err := s.readTask(id)
	if err != nil {
		return task, err
	}
	if task.Operation != "rename" && task.Operation != "move" {
		return task, errors.New("此操作不支持回滚")
	}
	if task.Status == "running" || task.Status == "needs_review" {
		return task, errors.New("原操作结果需要核对，不能自动回滚")
	}
	if task.Rollback != nil && (task.Rollback.Status == "completed" || task.Rollback.Status == "needs_review") {
		return task, errors.New("回滚已完成或结果需要手动核对，不能再次执行")
	}
	journal, err := core.Canonical(s.tasksPath)
	if err != nil {
		return task, err
	}
	steps, err := core.RollbackOrder(task.Items)
	if err != nil {
		return task, err
	}
	for _, step := range steps {
		if core.PathsOverlap(step.Current, journal) || core.PathsOverlap(step.Original, journal) {
			return task, errors.New("不能回滚 XFile 任务日志或包含日志的目录")
		}
	}
	return task, nil
}

func (s *FileService) PreviewRollback(id string) (core.RollbackPreview, error) {
	s.mu.Lock()
	busy := s.taskRunning || s.fileOperationRunning
	s.mu.Unlock()
	if busy {
		return core.RollbackPreview{}, errors.New("请等待当前文件操作结束")
	}
	task, err := s.rollbackTask(id)
	if err != nil {
		return core.RollbackPreview{}, err
	}
	steps, err := core.CheckRollback(context.Background(), task.Items)
	preview := core.RollbackPreview{TaskID: id, Items: steps}
	if task.Rollback != nil {
		preview.Completed = task.Rollback.Completed
	}
	return preview, err
}

func (s *FileService) RollbackOperation(id string) (task core.Task, err error) {
	if err = s.beginFileOperation(); err != nil {
		return task, err
	}
	defer s.finishFileOperation()
	task, err = s.rollbackTask(id)
	if err != nil {
		return task, err
	}
	s.mu.Lock()
	s.fileOperationID = id
	s.mu.Unlock()
	steps, checkErr := core.CheckRollback(context.Background(), task.Items)
	if task.Rollback == nil {
		task.Rollback = &core.OperationRollback{Total: len(steps), Started: time.Now()}
	}
	rollback := task.Rollback
	// Total remains the original number of changes across interrupted retries.
	if rollback.Total == 0 {
		for _, item := range task.Items {
			if item.Changed && item.Error == "" {
				rollback.Total++
			}
		}
	}
	save := func() error { return core.AtomicJSON(filepath.Join(task.Directory, "summary.json"), task) }
	defer func() { populateTaskSummary(&task); s.publishFileTask(task); s.recordTaskErrors(task) }()
	stop := func(cause error, uncertain bool) error {
		rollback.Status = "interrupted"
		if uncertain {
			rollback.Status = "needs_review"
		}
		rollback.Error = cause.Error()
		rollback.Finished = time.Now()
		if persistErr := save(); persistErr != nil {
			rollback.Status = "needs_review"
			rollback.Error = errors.Join(cause, persistErr).Error()
			return errors.Join(cause, fmt.Errorf("回滚日志保存失败，请手动核对：%w", persistErr))
		}
		if reportErr := writeRollbackReport(task); reportErr != nil {
			return errors.Join(cause, reportErr)
		}
		return cause
	}
	if checkErr != nil {
		err = stop(checkErr, false)
		return task, err
	}
	rollback.Status = "running"
	rollback.Error = ""
	rollback.Finished = time.Time{}
	if err = save(); err != nil {
		rollback.Status = "interrupted"
		rollback.Error = "无法保存回滚日志，回滚未执行：" + err.Error()
		return task, errors.New(rollback.Error)
	}
	s.publishFileTask(task)
	for _, step := range steps {
		// MoveRollbackEntry rechecks the parent, exact destination and fingerprint before writing.
		item := &task.Items[step.Index]
		item.RollbackState = "in_progress"
		if err = save(); err != nil {
			item.RollbackState = ""
			err = stop(fmt.Errorf("无法保存回滚意图，当前项未执行：%w", err), false)
			return task, err
		}
		uncertain, moveErr := core.MoveRollbackEntry(context.Background(), step.Current, step.Original, item.Fingerprint)
		if moveErr != nil {
			item.RollbackState = ""
			if uncertain {
				item.RollbackState = "needs_review"
			}
			err = stop(moveErr, uncertain)
			return task, err
		}
		core.AdvanceRollback(task.Items, step)
		rollback.Completed++
		if err = save(); err != nil {
			rollback.Status = "needs_review"
			rollback.Error = "文件已恢复，但保存回滚进度失败，请手动核对：" + err.Error()
			// On disk the current item remains in_progress, preventing unsafe retries.
			return task, errors.New(rollback.Error)
		}
		s.publishFileTask(task)
	}
	rollback.Status = "completed"
	rollback.Error = ""
	rollback.Finished = time.Now()
	if err = save(); err != nil {
		rollback.Status = "needs_review"
		rollback.Error = "文件已恢复，保存最终回滚状态失败：" + err.Error()
		return task, errors.New(rollback.Error)
	}
	if err = writeRollbackReport(task); err != nil {
		return task, err
	}
	return task, nil
}

func writeRollbackReport(task core.Task) error {
	var report strings.Builder
	fmt.Fprintf(&report, "# XFile 操作回滚记录\n\n任务：%s\n\n原执行状态：%s\n\n回滚状态：%s\n\n已恢复：%d / %d\n\n错误：%s\n\n", task.ID, task.Status, task.Rollback.Status, task.Rollback.Completed, task.Rollback.Total, task.Rollback.Error)
	for _, item := range task.Items {
		fmt.Fprintf(&report, "- 当前／原执行目标：%q\n  原路径：%q\n  回滚状态：%s\n\n", item.Target, item.Source, item.RollbackState)
	}
	if err := os.WriteFile(filepath.Join(task.Directory, "rollback.md"), []byte(report.String()), 0600); err != nil {
		return fmt.Errorf("回滚进度已保存，生成回滚报告失败：%w", err)
	}
	return nil
}
