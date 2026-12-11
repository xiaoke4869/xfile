//go:build !darwin

package main

import "fmt"

func localDiskImages() ([]diskImage, error) { return nil, nil }

func ejectLocalDiskImage(string) ([]string, error) {
	return nil, fmt.Errorf("此平台不支持推出磁盘映像")
}
