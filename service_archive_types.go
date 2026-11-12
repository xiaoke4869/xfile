package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"xfile/internal/core"
)

// Keep preferences beside tasks, so clearing task history cannot remove them.
func (s *FileService) archiveTypesPath() string {
	return filepath.Join(filepath.Dir(s.tasksPath), "archive-types.json")
}

func (s *FileService) ArchiveTypeRules() (core.ArchiveTypeRules, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.archiveTypesPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		defaults := core.DefaultArchiveTypeRules()
		if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
			err = core.AtomicJSON(path, defaults)
		}
		if err != nil {
			return core.ArchiveTypeRules{}, fmt.Errorf("初始化文件类型配置失败：%w", err)
		}
		return defaults, nil
	}
	if err != nil {
		return core.ArchiveTypeRules{}, fmt.Errorf("读取文件类型配置失败，原配置已保留：%w", err)
	}
	var rules core.ArchiveTypeRules
	if err = json.Unmarshal(data, &rules); err != nil {
		return rules, fmt.Errorf("文件类型配置损坏，未覆盖原文件：%w", err)
	}
	normalized, err := core.NormalizeArchiveTypeRules(rules)
	if err != nil {
		return rules, fmt.Errorf("文件类型配置无效，未覆盖原文件：%w", err)
	}
	return normalized, nil
}

func (s *FileService) SaveArchiveTypeRules(rules core.ArchiveTypeRules) (core.ArchiveTypeRules, error) {
	normalized, err := core.NormalizeArchiveTypeRules(rules)
	if err != nil {
		return core.ArchiveTypeRules{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taskRunning || s.fileOperationRunning {
		return core.ArchiveTypeRules{}, errors.New("请等待当前文件操作结束后保存类型配置")
	}
	path := s.archiveTypesPath()
	if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
		err = core.AtomicJSON(path, normalized)
	}
	if err != nil {
		return core.ArchiveTypeRules{}, fmt.Errorf("保存文件类型配置失败，原配置已保留：%w", err)
	}
	return normalized, nil
}
