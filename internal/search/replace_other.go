//go:build !windows

package search

import "os"

func replaceSnapshot(from, to string) error { return os.Rename(from, to) }
