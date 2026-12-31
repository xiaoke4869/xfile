//go:build !darwin && !windows

package search

import (
	"context"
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
		entries, err := f.ReadDir(256)
		for _, d := range entries {
			if e := ctx.Err(); e != nil {
				return e
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			item := dirItem{Name: d.Name(), Object: objectID(info), Size: info.Size(), Modified: info.ModTime().UnixMilli(), Regular: info.Mode().IsRegular()}
			if d.IsDir() {
				item.Flags |= flagDir
			}
			if d.Type()&os.ModeSymlink != 0 {
				item.Flags |= flagLink
			}
			if e := visit(item); e != nil {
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
func objectID(info os.FileInfo) uint64 {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Ino)
	}
	return 0
}
func networkPath(string) bool { return false }
