package main

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var setDiskThreadErrorMode = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadErrorMode")

func localDisk(path string) (LocalDiskDetails, error) {
	root, err := diskRoot(path)
	if err != nil {
		return LocalDiskDetails{}, err
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return LocalDiskDetails{}, err
	}
	if mask&(1<<(root[0]-'A')) == 0 {
		return LocalDiskDetails{}, fmt.Errorf("drive is no longer available")
	}
	// Avoid an OS modal dialog for removable drives without media. Error mode is thread-local.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var previous uint32
	ok, _, _ := setDiskThreadErrorMode.Call(windows.SEM_FAILCRITICALERRORS, uintptr(unsafe.Pointer(&previous)))
	if ok != 0 {
		defer setDiskThreadErrorMode.Call(uintptr(previous), 0)
	}
	ptr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return LocalDiskDetails{}, err
	}
	detail := LocalDiskDetails{Path: root, Name: "本地磁盘 (" + root[:2] + ")"}
	// Both values are scoped to the calling user's quota by GetDiskFreeSpaceEx.
	if err := windows.GetDiskFreeSpaceEx(ptr, &detail.FreeBytes, &detail.TotalBytes, nil); err == nil && detail.TotalBytes > 0 && detail.FreeBytes <= detail.TotalBytes {
		detail.CapacityKnown = true
	} else {
		detail.FreeBytes = 0
		detail.TotalBytes = 0
	}
	var label [261]uint16
	if windows.GetVolumeInformation(ptr, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) == nil {
		if name := windows.UTF16ToString(label[:]); name != "" {
			detail.Name = name + " (" + root[:2] + ")"
		}
	}
	return detail, nil
}

func localDisks() ([]Location, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	return diskLocations(mask), nil
}
