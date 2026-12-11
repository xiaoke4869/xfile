package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"xfile/internal/core"
)

// ValidateDirectory checks an existing readable directory without scanning its contents.
func (s *FileService) ValidateDirectory(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("请输入目录路径")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("请输入完整的绝对目录路径")
	}
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("请选择实际目录，不支持链接")
	}
	if !info.IsDir() {
		return "", errors.New("此路径为文件，请选择目录")
	}
	dir, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if _, err = dir.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return core.Canonical(path)
}

// ValidateTargetDirectory checks the nearest existing ancestor without creating directories.
func (s *FileService) ValidateTargetDirectory(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("请输入目录路径")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("请输入完整的绝对目录路径")
	}
	path = filepath.Clean(path)
	if err := core.CheckParents(path); err != nil {
		return "", err
	}
	for current := path; ; current = filepath.Dir(current) {
		if _, err := os.Lstat(current); err == nil {
			if _, err := s.ValidateDirectory(current); err != nil {
				return "", err
			}
			break
		} else if !os.IsNotExist(err) || filepath.Dir(current) == current {
			return "", err
		}
	}
	return core.Canonical(path)
}
func (s *FileService) validateExistingDirectories(paths ...string) error {
	for _, path := range paths {
		if _, err := s.ValidateDirectory(path); err != nil {
			return err
		}
	}
	return nil
}
