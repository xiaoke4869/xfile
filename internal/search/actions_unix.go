//go:build !windows

package search

import "os"

func pathObjectID(_ string, i os.FileInfo) (uint64, error) { return objectID(i), nil }
func reparse(os.FileInfo) bool                             { return false }
