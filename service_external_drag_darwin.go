//go:build darwin && !ios && !server

package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>

int xfile_start_file_drag(void *native_window, const char *const *paths, int count);
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func startNativeFileDrag(nativeWindow unsafe.Pointer, paths []string) error {
	if nativeWindow == nil || len(paths) == 0 {
		return errors.New("没有可拖动的文件")
	}
	cPaths := make([]*C.char, len(paths))
	for i, path := range paths {
		cPaths[i] = C.CString(path)
	}
	defer func() {
		for _, path := range cPaths {
			C.free(unsafe.Pointer(path))
		}
	}()
	ok := application.InvokeSyncWithResult(func() bool {
		return C.xfile_start_file_drag(nativeWindow, (**C.char)(unsafe.Pointer(&cPaths[0])), C.int(len(cPaths))) != 0
	})
	if !ok {
		return errors.New("无法启动系统文件拖动")
	}
	return nil
}
