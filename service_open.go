package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// OpenFile delegates a local file to the operating system's default application.
func (s *FileService) OpenFile(path string) error {
	return openLocalFile(path, func(target string) error {
		if s.app == nil {
			return errors.New("请在桌面客户端中打开文件")
		}
		return s.app.Browser.OpenFile(target)
	})
}

// OpenContainingDirectory opens the parent directory in the system file manager.
func (s *FileService) OpenContainingDirectory(path string) error {
	return openInFileManager(path, false, runtime.GOOS, func(name string, args ...string) error {
		return exec.Command(name, args...).Start()
	})
}

// RevealInFileManager selects the item in the system file manager.
func (s *FileService) RevealInFileManager(path string) error {
	return openInFileManager(path, true, runtime.GOOS, func(name string, args ...string) error {
		return exec.Command(name, args...).Start()
	})
}

func openInFileManager(path string, reveal bool, platform string, start func(string, ...string) error) error {
	if !filepath.IsAbs(path) {
		return errors.New("请选择有效的本地文件或目录")
	}
	target := filepath.Clean(path)
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
		return errors.New("不支持链接或特殊文件")
	}
	name, args := "", []string(nil)
	switch platform {
	case "darwin":
		name = "open"
		if reveal {
			args = []string{"-R", target}
		} else {
			args = []string{filepath.Dir(target)}
		}
	case "windows":
		name = "explorer.exe"
		if reveal {
			args = []string{"/select," + target}
		} else {
			args = []string{filepath.Dir(target)}
		}
	default:
		return errors.New("当前平台不支持系统文件管理器")
	}
	return start(name, args...)
}

func openLocalFile(path string, launch func(string) error) error {
	if !filepath.IsAbs(path) {
		return errors.New("请选择有效的本地文件")
	}
	target := filepath.Clean(path)
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("只能打开普通文件，不支持目录、链接或特殊文件")
	}
	return launch(target)
}
