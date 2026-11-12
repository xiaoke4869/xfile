package core

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const ArchiveScanLimit = 10000
const ArchiveScanTimeout = 30 * time.Second

// One budget covers both trees, including excluded entries and empty directories.
type archiveScanner struct{ entries int }

func (s *archiveScanner) walk(ctx context.Context, root string, visit func(string, fs.DirEntry) error) error {
	if err := CheckContext(ctx); err != nil {
		return err
	}
	dir, err := os.Open(root)
	if err != nil {
		return err
	}
	entries := []fs.DirEntry{}
	for {
		if err = CheckContext(ctx); err != nil {
			dir.Close()
			return err
		}
		batch, readErr := dir.ReadDir(min(128, ArchiveScanLimit-s.entries+1))
		s.entries += len(batch)
		if s.entries > ArchiveScanLimit {
			dir.Close()
			return fmt.Errorf("归档扫描超过 %d 个文件及目录（包含目标已有项目和排除项），请选择更小的目录或关闭递归", ArchiveScanLimit)
		}
		entries = append(entries, batch...)
		if readErr != nil {
			dir.Close()
			if readErr != io.EOF {
				return readErr
			}
			break
		}
	}
	// Preserve stable plan IDs regardless of the filesystem's enumeration order.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if err = CheckContext(ctx); err != nil {
			return err
		}
		path := filepath.Join(root, entry.Name())
		err = visit(path, entry)
		if err == filepath.SkipDir && entry.IsDir() {
			continue
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if err = s.walk(ctx, path, visit); err != nil {
				return err
			}
		}
	}
	return CheckContext(ctx)
}

func (s *archiveScanner) targetEntries(ctx context.Context, target string) ([]Entry, error) {
	result := []Entry{}
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return result, CheckContext(ctx)
	} else if err != nil {
		return nil, err
	}
	err := s.walk(ctx, target, func(path string, d fs.DirEntry) error {
		info, err := d.Info()
		if err != nil {
			return err
		}
		result = append(result, Entry{Path: path, Name: d.Name(), Dir: d.IsDir(), Size: info.Size(), Modified: info.ModTime().UnixNano(), Link: d.Type()&os.ModeSymlink != 0, Regular: info.Mode().IsRegular()})
		return nil
	})
	return result, err
}
