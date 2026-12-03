//go:build !windows

package core

import "io/fs"

func compareReparse(_ string, info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }
