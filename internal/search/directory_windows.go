package search

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func winPath(path string) string {
	if strings.HasPrefix(path, `\\?\`) {
		return path
	}
	if strings.HasPrefix(path, `\\`) {
		return `\\?\UNC\` + path[2:]
	}
	return `\\?\` + path
}
func openDirectory(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(winPath(path))
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(p, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}
func readDirectory(ctx context.Context, path string, visit func(dirItem) error) error {
	h, err := openDirectory(path)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	batch := directoryBufferPool.Get().(*[64 << 10]byte)
	defer directoryBufferPool.Put(batch)
	buf := batch[:]
	firstBatch := true
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		err = windows.GetFileInformationByHandleEx(h, windows.FileIdBothDirectoryInfo, &buf[0], uint32(len(buf)))
		if err == windows.ERROR_NO_MORE_FILES {
			return nil
		}
		if firstBatch && (err == windows.ERROR_INVALID_PARAMETER || err == windows.ERROR_NOT_SUPPORTED) {
			return readWindowsFallback(ctx, path, visit)
		}
		if err != nil {
			return err
		}
		firstBatch = false
		if err = parseWindowsDirectory(buf, visit); err != nil {
			return err
		}
	}
}
func readWindowsFallback(ctx context.Context, path string, visit func(dirItem) error) error {
	p, err := windows.UTF16PtrFromString(winPath(filepath.Join(path, "*")))
	if err != nil {
		return err
	}
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(p, &data)
	if err == windows.ERROR_FILE_NOT_FOUND {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.FindClose(h)
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		name, e := decodeWindowsZName(data.FileName[:])
		if e != nil {
			return e
		}
		if name != "." && name != ".." {
			n := dirItem{Name: name, Regular: data.FileAttributes&(0x10|0x400|0x40) == 0, Size: int64(data.FileSizeHigh)<<32 | int64(data.FileSizeLow), Modified: data.LastWriteTime.Nanoseconds() / 1e6}
			n.Object, err = pathObjectID(filepath.Join(path, name), nil)
			if err != nil {
				return err
			}
			if data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
				n.Flags |= flagDir
			}
			if data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				n.Flags |= flagLink
			}
			if data.FileAttributes&windows.FILE_ATTRIBUTE_HIDDEN != 0 {
				n.Flags |= flagHidden
			}
			if err = visit(n); err != nil {
				return err
			}
		}
		err = windows.FindNextFile(h, &data)
		if err == windows.ERROR_NO_MORE_FILES {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
func volumeRoot(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	if err = windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf), nil
}
func volumeID(path string) (string, error) {
	root, err := volumeRoot(path)
	if err != nil {
		return "", err
	}
	p, _ := windows.UTF16PtrFromString(root)
	guid := make([]uint16, 128)
	if err = windows.GetVolumeNameForVolumeMountPoint(p, &guid[0], uint32(len(guid))); err != nil {
		return "", err
	}
	var serial uint32
	if err = windows.GetVolumeInformation(p, nil, 0, &serial, nil, nil, nil, 0); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%08x", windows.UTF16ToString(guid), serial), nil
}
func objectID(os.FileInfo) uint64 { return 0 }
func reparse(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func pathObjectID(path string, _ os.FileInfo) (uint64, error) {
	p, err := windows.UTF16PtrFromString(winPath(path))
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var i windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &i); err != nil {
		return 0, err
	}
	return uint64(i.FileIndexHigh)<<32 | uint64(i.FileIndexLow), nil
}
func networkPath(path string) bool {
	if strings.HasPrefix(path, `\\`) {
		return true
	}
	root, err := volumeRoot(path)
	if err != nil {
		return false
	}
	p, _ := windows.UTF16PtrFromString(root)
	return windows.GetDriveType(p) == windows.DRIVE_REMOTE
}
func replaceSnapshot(from, to string) error {
	a, err := windows.UTF16PtrFromString(winPath(from))
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(winPath(to))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(a, b, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
