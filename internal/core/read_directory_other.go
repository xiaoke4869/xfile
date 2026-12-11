//go:build !windows

package core

import "os"

// ReadDirectory lists an absolute directory using the platform's standard reader.
func ReadDirectory(path string) ([]os.DirEntry, error) {
	return os.ReadDir(path)
}
