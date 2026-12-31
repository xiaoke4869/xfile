//go:build (!darwin || ios || server) && !windows

package main

import (
	"errors"
	"unsafe"
)

func startNativeFileDrag(_ unsafe.Pointer, _ []string) error {
	return errors.New("当前平台不支持外部文件拖动")
}
