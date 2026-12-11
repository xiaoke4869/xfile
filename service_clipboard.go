package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"xfile/internal/core"
)

// The application clipboard is shared by native windows. It stores the source
// identity, so a later paste cannot silently move a replacement at the same path.
type FileClipboard struct {
	Paths []string `json:"paths"`
	Cut   bool     `json:"cut"`
}

func (s *FileService) FileClipboard() FileClipboard {
	s.mu.Lock()
	defer s.mu.Unlock()
	return FileClipboard{Paths: append([]string{}, s.fileClipboard.Paths...), Cut: s.fileClipboard.Cut}
}

func (s *FileService) SetFileClipboard(paths []string, cut bool) (FileClipboard, error) {
	sources, err := s.operationPaths(paths)
	if err != nil {
		return FileClipboard{}, err
	}
	info := make(map[string]os.FileInfo, len(sources))
	for _, path := range sources {
		stat, err := os.Lstat(path)
		if err != nil {
			return FileClipboard{}, err
		}
		info[path] = stat
	}
	s.mu.Lock()
	s.fileClipboard = FileClipboard{Paths: sources, Cut: cut}
	s.clipboardInfo = info
	s.clipboardRevision++
	s.mu.Unlock()
	return s.FileClipboard(), nil
}

func (s *FileService) PasteFileClipboard(ctx context.Context, target string) (core.OperationResult, error) {
	w := callerWindow(ctx)
	if w == nil || w.Name() != "main" {
		return core.OperationResult{}, errors.New("请在文件浏览窗口中粘贴")
	}
	s.mu.Lock()
	id, registered := s.windowIDs[w.Name()]
	s.mu.Unlock()
	if !registered || id != w.ID() {
		return core.OperationResult{}, errors.New("文件浏览窗口已关闭，请重新打开")
	}
	return s.pasteFileClipboard(target)
}

func (s *FileService) pasteFileClipboard(target string) (core.OperationResult, error) {
	s.mu.Lock()
	clipboard := s.fileClipboard
	revision := s.clipboardRevision
	identities := make(map[string]os.FileInfo, len(s.clipboardInfo))
	for path, info := range s.clipboardInfo {
		identities[path] = info
	}
	s.mu.Unlock()
	if len(clipboard.Paths) == 0 {
		return core.OperationResult{}, errors.New("没有可粘贴的项目")
	}
	for _, path := range clipboard.Paths {
		info, err := os.Lstat(path)
		if err != nil {
			return core.OperationResult{}, err
		}
		previous := identities[path]
		if previous == nil || !os.SameFile(previous, info) || previous.Mode().Type() != info.Mode().Type() {
			return core.OperationResult{}, errors.New("来源项目已变化，请重新复制或剪切：" + filepath.Base(path))
		}
	}
	result, err := s.TransferEntries(clipboard.Paths, target, clipboard.Cut)
	if clipboard.Cut {
		succeeded := map[string]bool{}
		for _, item := range result.Items {
			if item.Error == "" {
				succeeded[item.Source] = true
			}
		}
		s.mu.Lock()
		if revision == s.clipboardRevision {
			remaining := []string{}
			for _, path := range clipboard.Paths {
				if !succeeded[path] {
					remaining = append(remaining, path)
				} else {
					delete(s.clipboardInfo, path)
				}
			}
			s.fileClipboard.Paths = remaining
		}
		s.mu.Unlock()
	}
	return result, err
}
