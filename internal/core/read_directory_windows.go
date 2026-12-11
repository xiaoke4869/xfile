package core

import (
	"os"
	"syscall"
)

// ReadDirectory lists an absolute directory without requesting file-content access.
func ReadDirectory(path string) ([]os.DirEntry, error) {
	p, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return nil, &os.PathError{Op: "readdir", Path: path, Err: err}
	}
	// GENERIC_READ also requires read-attributes/EA/control rights that a drive's
	// ACL may withhold even when FILE_LIST_DIRECTORY is allowed.
	h, err := syscall.CreateFile(p, syscall.FILE_LIST_DIRECTORY,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "readdir", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	return f.ReadDir(-1)
}
