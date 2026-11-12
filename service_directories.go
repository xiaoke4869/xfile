package main

import (
	"errors"
	"fmt"
	"xfile/internal/core"
)

func (s *FileService) PreviewTextDirectories(directory, text, format string) (core.DirectoryCreationPlan, error) {
	p, err := core.PlanTextDirectories(directory, text, format)
	if err != nil {
		return p, err
	}
	journal, err := core.Canonical(s.tasksPath)
	if err != nil {
		return p, err
	}
	key := core.ProbeNameKey(journal)
	for _, item := range p.Items {
		if core.Within(key(journal), key(item.Path)) || core.Within(key(journal), key(p.Directory)) {
			return p, errors.New("不能在 XFile 任务日志目录内创建目录")
		}
	}
	return p, nil
}

func (s *FileService) CreateTextDirectories(directory, text, format, previewID string) (core.OperationResult, error) {
	// Validate before journaling, then repeat under the shared mutation lock.
	p, err := s.PreviewTextDirectories(directory, text, format)
	if err != nil {
		return core.OperationResult{}, err
	}
	if previewID == "" || p.ID != previewID || len(p.Issues) > 0 || p.Create == 0 {
		return core.OperationResult{}, errors.New("目录计划已变化或包含问题，请重新预览后创建")
	}
	paths := []string{}
	for _, item := range p.Items {
		if !item.Existing {
			paths = append(paths, item.Path)
		}
	}
	return s.fileOperation("create_directories", paths, p.Directory, func() (core.OperationResult, error) {
		current, err := s.PreviewTextDirectories(directory, text, format)
		if err != nil {
			return core.OperationResult{}, err
		}
		if current.ID != previewID {
			return core.OperationResult{}, fmt.Errorf("目录计划已变化，请重新预览后创建")
		}
		return core.CreatePlannedDirectories(current), nil
	})
}
