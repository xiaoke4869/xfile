//go:build !darwin && !windows

package search

import (
	"context"
	"os"
)

func Suggestions() []Root {
	home, err := os.UserHomeDir()
	if err != nil {
		return []Root{}
	}
	return []Root{{Path: home}}
}
func fastAvailable() bool { return false }
func watchRoot(context.Context, string, *tree, func(watchNotice)) (watchState, error) {
	return watchState{Mode: "scan"}, nil
}
