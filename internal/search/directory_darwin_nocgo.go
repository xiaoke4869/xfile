//go:build darwin && !cgo

package search

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

func readDirectory(ctx context.Context, path string, visit func(dirItem) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		items, err := f.Readdir(256)
		for _, i := range items {
			if e := ctx.Err(); e != nil {
				return e
			}
			n := dirItem{Name: i.Name(), Object: objectID(i), Size: i.Size(), Modified: i.ModTime().UnixMilli(), Regular: i.Mode().IsRegular()}
			if i.IsDir() {
				n.Flags |= flagDir
			}
			if i.Mode()&os.ModeSymlink != 0 {
				n.Flags |= flagLink
			}
			if st, ok := i.Sys().(*syscall.Stat_t); ok && st.Flags&0x8000 != 0 {
				n.Flags |= flagHidden
			}
			if e := visit(n); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
func volumeID(path string) (string, error) {
	var s syscall.Stat_t
	if e := syscall.Stat(path, &s); e != nil {
		return "", e
	}
	return fmt.Sprint(s.Dev), nil
}
func objectID(i os.FileInfo) uint64 {
	if s, ok := i.Sys().(*syscall.Stat_t); ok {
		return s.Ino
	}
	return 0
}
func networkPath(path string) bool {
	var s syscall.Statfs_t
	return syscall.Statfs(path, &s) == nil && s.Flags&0x1000 == 0
}
func watchRoot(context.Context, string, *tree, func(watchNotice)) (watchState, error) {
	return watchState{Mode: "scan"}, errors.New("当前构建未启用原生 FSEvents")
}
