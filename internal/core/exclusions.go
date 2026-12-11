package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// PathExcluder matches complete paths and their descendants. It intentionally
// uses lexical paths so a missing internal directory is protected as well.
type PathExcluder struct{ roots []string }

func NewPathExcluder(paths ...string) *PathExcluder {
	roots := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, raw := range paths {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		p, err := filepath.Abs(filepath.Clean(raw))
		if err != nil {
			continue
		}
		p = filepath.Clean(p)
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}
		if !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	return &PathExcluder{roots: roots}
}

func (e *PathExcluder) Matches(path string) bool {
	if e == nil {
		return false
	}
	p, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	for _, root := range e.roots {
		if p == root || strings.HasPrefix(p, root+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}
