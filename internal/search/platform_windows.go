package search

import (
	"context"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func Suggestions() []Root {
	buf := make([]uint16, 512)
	n, err := windows.GetLogicalDriveStrings(uint32(len(buf)), &buf[0])
	if err != nil || n > uint32(len(buf)) {
		return []Root{}
	}
	roots := []Root{}
	start := 0
	for i, c := range buf[:n] {
		if c == 0 {
			path := windows.UTF16ToString(buf[start:i])
			start = i + 1
			if path != "" {
				p, _ := windows.UTF16PtrFromString(path)
				if windows.GetDriveType(p) == windows.DRIVE_FIXED {
					roots = append(roots, Root{Path: path})
				}
			}
		}
	}
	if len(roots) == 0 {
		if home, e := os.UserHomeDir(); e == nil {
			roots = append(roots, Root{Path: home})
		}
	}
	return roots
}
func fastAvailable() bool { return true }
func watchRoot(ctx context.Context, path string, _ *tree, notify func(watchNotice)) (watchState, error) {
	p, err := windows.UTF16PtrFromString(winPath(path))
	if err != nil {
		return watchState{Mode: "scan"}, err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return watchState{Mode: "scan"}, err
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return watchState{Mode: "scan"}, err
	}
	mask := uint32(windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SECURITY)
	if ctx.Value(sizeScanKey{}) != nil {
		mask |= windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	}
	go func() {
		defer windows.CloseHandle(h)
		defer windows.CloseHandle(event)
		buf := make([]byte, 64<<10)
		for {
			ov := windows.Overlapped{HEvent: event}
			_ = windows.ResetEvent(event)
			err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, mask, nil, &ov, 0)
			if err != nil && err != windows.ERROR_IO_PENDING {
				notify(watchNotice{Full: true, Err: err})
				return
			}
			for {
				if ctx.Err() != nil {
					windows.CancelIoEx(h, &ov)
					var done uint32
					_ = windows.GetOverlappedResult(h, &ov, &done, true)
					return
				}
				state, e := windows.WaitForSingleObject(event, 200)
				if e != nil {
					_ = windows.CancelIoEx(h, &ov)
					var n uint32
					_ = windows.GetOverlappedResult(h, &ov, &n, true)
					notify(watchNotice{Full: true, Err: e})
					return
				}
				if state == windows.WAIT_OBJECT_0 {
					break
				}
			}
			var done uint32
			err = windows.GetOverlappedResult(h, &ov, &done, false)
			if err != nil {
				notify(watchNotice{Full: true, Err: err})
				return
			}
			if done == 0 {
				notify(watchNotice{Full: true})
				continue
			}
			notice, e := directoryNotice(path, buf[:done], filepath.Join, filepath.Dir)
			if e != nil {
				notify(watchNotice{Full: true})
			} else {
				notify(notice)
			}
		}
	}()
	return watchState{Mode: "directory_events"}, nil
}
func notificationPaths(root string, data []byte) ([]string, error) {
	return decodeDirectoryNotifications(root, data, filepath.Join, filepath.Dir)
}
