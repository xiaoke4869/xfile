//go:build !windows

package core

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func rollbackIdentity(path string, info os.FileInfo) (string, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("无法读取文件身份：%s", path)
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}

func rollbackDirectoryAccess(path string) error { return unix.Access(path, unix.W_OK|unix.X_OK) }
