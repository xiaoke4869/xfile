//go:build !darwin && !windows

package core

import (
	"io/fs"
	"time"
)

func directoryCreatedTime(info fs.FileInfo) time.Time { return time.Time{} }
