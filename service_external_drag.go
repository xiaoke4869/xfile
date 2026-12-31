package main

import (
	"context"
	"errors"

	"xfile/internal/core"
)

// StartExternalFileDrag exposes real filesystem entries to the native desktop
// drag-and-drop system. It does not perform a file operation itself.
func (s *FileService) StartExternalFileDrag(ctx context.Context, paths []string) error {
	window := callerWindow(ctx)
	if window == nil || window.Name() != "main" {
		return errors.New("请在文件浏览窗口中拖动文件")
	}
	s.mu.Lock()
	registered := s.windowIDs[window.Name()] == window.ID()
	busy := s.taskRunning || s.fileOperationRunning
	s.mu.Unlock()
	if !registered {
		return errors.New("文件浏览窗口已关闭，请重新打开")
	}
	if busy {
		return errors.New("请等待当前文件操作结束")
	}
	// External dragging is read-only. Keep the normal file/link/root validation
	// and parent-child collapsing, while allowing users to drag task-log files
	// out of XFile because no XFile-owned data is being modified.
	sources, err := core.SelectedPaths(paths)
	if err != nil {
		return err
	}
	if err := startNativeFileDrag(window.NativeWindow(), sources); err != nil {
		s.RecordSystemLog("error", "StartExternalFileDrag", err.Error(), "")
		return err
	}
	return nil
}
