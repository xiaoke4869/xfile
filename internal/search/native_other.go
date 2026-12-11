//go:build !windows

package search

import "context"

func RunIndexer([]string) (bool, int) { return false, 0 }
func startNative(context.Context, string, string, func(watchNotice)) (*nativeScanner, error) {
	return nil, nil
}
