package main

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
	"xfile/internal/core"
)

type TextFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Version string `json:"version"`
}

var errNotText = errors.New("仅支持 UTF-8 纯文本，无法编辑此文件")

func textVersion(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func validText(content string) bool {
	return utf8.ValidString(content) && !strings.ContainsRune(content, 0)
}

func (s *FileService) textPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("请选择有效的本地文本文件")
	}
	target := filepath.Clean(path)
	if err := core.CheckParents(filepath.Dir(target)); err != nil {
		return "", err
	}
	journal, err := core.Canonical(s.tasksPath)
	if err != nil {
		return "", err
	}
	key := core.ProbeNameKey(journal)
	if core.Within(key(journal), key(target)) {
		return "", errors.New("不能编辑 XFile 任务日志")
	}
	return target, nil
}

func readText(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("只能编辑普通文本文件，不支持目录、链接或特殊文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, errors.New("文件已变化，请重新打开")
	}
	reader := bufio.NewReader(file)
	sample, err := reader.Peek(512)
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	if !strings.HasPrefix(http.DetectContentType(sample), "text/") {
		return nil, nil, errNotText
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, nil, err
	}
	if !validText(string(data)) {
		return nil, nil, errNotText
	}
	return data, info, nil
}

func textResult(path string, data []byte) TextFile {
	content := strings.TrimPrefix(string(data), "\ufeff")
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	return TextFile{Path: path, Content: content, Version: textVersion(data)}
}

func (s *FileService) ReadTextFile(path string) (TextFile, error) {
	target, err := s.textPath(path)
	if err != nil {
		return TextFile{}, err
	}
	data, _, err := readText(target)
	if err != nil {
		return TextFile{}, err
	}
	return textResult(target, data), nil
}

// Only unsupported content falls back to the system application; filesystem errors stay visible.
func (s *FileService) ReadTextFileForOpen(path string) (*TextFile, error) {
	file, err := s.ReadTextFile(path)
	if errors.Is(err, errNotText) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &file, nil
}

func checkTextName(name string) error {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\\x00<>:\"|?*") || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return errors.New("请输入有效的文本文件名，不能包含路径分隔符或非法字符")
	}
	return nil
}

func (s *FileService) CreateTextFile(directory, name, content string) (TextFile, error) {
	if err := checkTextName(name); err != nil {
		return TextFile{}, err
	}
	if !validText(content) {
		return TextFile{}, errors.New("仅支持 UTF-8 纯文本")
	}
	if !filepath.IsAbs(directory) {
		return TextFile{}, errors.New("请选择有效的本地目录")
	}
	target, err := s.textPath(filepath.Join(directory, name))
	if err != nil {
		return TextFile{}, err
	}
	if err = s.beginFileOperation(); err != nil {
		return TextFile{}, err
	}
	defer s.finishFileOperation()
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if os.IsExist(err) {
		return TextFile{}, errors.New("同名项目已存在，请修改文件名")
	}
	if err != nil {
		return TextFile{}, err
	}
	data := []byte(content)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(target)
		return TextFile{}, err
	}
	return textResult(target, data), nil
}

func (s *FileService) SaveTextFile(path, content, version string) (TextFile, error) {
	return s.SaveTextFileNamed(path, filepath.Base(path), content, version)
}

// SaveTextFileNamed commits a name change only when the edited content is ready to save.
func (s *FileService) SaveTextFileNamed(path, name, content, version string) (TextFile, error) {
	if err := checkTextName(name); err != nil {
		return TextFile{}, err
	}
	if !validText(content) {
		return TextFile{}, errors.New("仅支持 UTF-8 纯文本")
	}
	target, err := s.textPath(path)
	if err != nil {
		return TextFile{}, err
	}
	if err = s.beginFileOperation(); err != nil {
		return TextFile{}, err
	}
	defer s.finishFileOperation()
	original, info, err := readText(target)
	if err != nil {
		return TextFile{}, err
	}
	if version == "" || textVersion(original) != version {
		return TextFile{}, errors.New("文件已被其他程序修改，请保留当前内容并重新打开文件")
	}
	if info.Mode().Perm()&0222 == 0 {
		return TextFile{}, errors.New("文件为只读，无法保存")
	}
	destination, err := s.textPath(filepath.Join(filepath.Dir(target), name))
	if err != nil {
		return TextFile{}, err
	}
	caseOnly := false
	if destination != target {
		existing, statErr := os.Lstat(destination)
		if statErr == nil {
			key := core.ProbeNameKey(filepath.Dir(target))
			if key(target) != key(destination) || !os.SameFile(info, existing) {
				return TextFile{}, errors.New("同名项目已存在，请修改文件名")
			}
			caseOnly = true
		} else if !os.IsNotExist(statErr) {
			return TextFile{}, statErr
		}
	}
	if strings.Contains(string(original), "\r\n") {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	} else if strings.Contains(string(original), "\r") {
		content = strings.ReplaceAll(content, "\n", "\r")
	}
	if strings.HasPrefix(string(original), "\ufeff") {
		content = "\ufeff" + content
	}
	data := []byte(content)
	file, err := os.CreateTemp(filepath.Dir(target), ".xfile-text-*")
	if err != nil {
		return TextFile{}, err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return TextFile{}, err
	}
	current, currentInfo, err := readText(target)
	if err != nil {
		return TextFile{}, err
	}
	if !os.SameFile(info, currentInfo) || textVersion(current) != version {
		return TextFile{}, errors.New("文件已被其他程序修改，请保留当前内容并重新打开文件")
	}
	if caseOnly {
		// Stage the original so case-insensitive filesystems adopt the exact new spelling.
		backupDir, err := os.MkdirTemp(filepath.Dir(target), ".xfile-text-backup-*")
		if err != nil {
			return TextFile{}, err
		}
		defer os.Remove(backupDir)
		backup := filepath.Join(backupDir, "original")
		if err = core.MoveExclusive(target, backup); err != nil {
			return TextFile{}, err
		}
		current, currentInfo, err = readText(backup)
		if err == nil && (!os.SameFile(info, currentInfo) || textVersion(current) != version) {
			err = errors.New("文件已被其他程序修改，请保留当前内容并重新打开文件")
		}
		if err == nil {
			err = core.MoveExclusive(file.Name(), destination)
		}
		if err != nil {
			if rollback := core.MoveExclusive(backup, target); rollback != nil {
				return TextFile{}, fmt.Errorf("改名失败：%v；原文件保留在 %s（恢复失败：%v）", err, backup, rollback)
			}
			return TextFile{}, err
		}
		if err = os.Remove(backup); err != nil {
			return TextFile{}, fmt.Errorf("新内容已保存在 %s；原文件备份未能清理：%s：%v", destination, backup, err)
		}
	} else if destination == target {
		if err = os.Rename(file.Name(), destination); err != nil {
			return TextFile{}, err
		}
	} else {
		if err = core.MoveExclusive(file.Name(), destination); err != nil {
			if os.IsExist(err) {
				return TextFile{}, errors.New("同名项目已存在，请修改文件名")
			}
			return TextFile{}, err
		}
		current, currentInfo, err = readText(target)
		if err == nil && (!os.SameFile(info, currentInfo) || textVersion(current) != version) {
			err = errors.New("文件已被其他程序修改，请保留当前内容并重新打开文件")
		}
		if err == nil {
			err = os.Remove(target)
		}
		if err != nil {
			if rollback := os.Remove(destination); rollback != nil {
				return TextFile{}, fmt.Errorf("改名未完成：%v；新内容仍保留在 %s：%v", err, destination, rollback)
			}
			return TextFile{}, err
		}
	}
	return textResult(destination, data), nil
}
