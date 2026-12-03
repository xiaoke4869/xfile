package core

import (
	"io/fs"
	"syscall"
)

func compareReparse(path string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	name, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return true
	}
	attrs, err := syscall.GetFileAttributes(name)
	return err != nil || attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
