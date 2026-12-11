//go:build !windows && !darwin

package main

import "fmt"

func localDisk(root string) (LocalDiskDetails, error) {
	return LocalDiskDetails{}, fmt.Errorf("local disks are not available on this platform")
}

func localDisks() ([]Location, error) {
	return []Location{}, nil
}
