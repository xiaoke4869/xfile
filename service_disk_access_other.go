//go:build !darwin

package main

func shouldShowDiskAccessGuide() bool { return false }
