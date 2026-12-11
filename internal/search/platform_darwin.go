//go:build darwin

package search

import (
	"os"
	"syscall"
)

type syscallStatfs = syscall.Statfs_t

func statfsPath(path string, s *syscallStatfs) error { return syscall.Statfs(path, s) }
func mountName(s *syscallStatfs) string {
	b := make([]byte, 0, len(s.Mntonname))
	for _, c := range s.Mntonname {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}
func Suggestions() []Root {
	home, err := os.UserHomeDir()
	if err != nil {
		return []Root{}
	}
	return []Root{{Path: home}}
}
func fastAvailable() bool { return false }
