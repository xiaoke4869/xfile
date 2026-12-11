package core

import (
	"io/fs"
	"syscall"
	"time"
)

func directoryCreatedTime(info fs.FileInfo) time.Time {
	stat, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || (stat.CreationTime.HighDateTime == 0 && stat.CreationTime.LowDateTime == 0) {
		return time.Time{}
	}
	return time.Unix(0, stat.CreationTime.Nanoseconds())
}
