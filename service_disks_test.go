package main

import (
	"reflect"
	"runtime"
	"testing"
)

func TestDiskLocations(t *testing.T) {
	for _, tc := range []struct {
		name string
		mask uint32
		want []Location
	}{
		{"empty", 0, []Location{}},
		{"noncontiguous", 1<<2 | 1<<3 | 1<<5, []Location{{"本地磁盘 (C:)", "C:\\"}, {"本地磁盘 (D:)", "D:\\"}, {"本地磁盘 (F:)", "F:\\"}}},
		{"bounds", 1 | 1<<25 | 1<<31, []Location{{"本地磁盘 (A:)", "A:\\"}, {"本地磁盘 (Z:)", "Z:\\"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := diskLocations(tc.mask); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("diskLocations(%x) = %+v, want %+v", tc.mask, got, tc.want)
			}
		})
	}
	all := diskLocations((1 << 26) - 1)
	if len(all) != 26 || all[0].Path != "A:\\" || all[25].Path != "Z:\\" {
		t.Fatalf("all assigned letters must be retained: %+v", all)
	}
}

func TestLocalDisksPlatform(t *testing.T) {
	s := &FileService{}
	info, err := s.Home()
	if err != nil || info.Platform != runtime.GOOS {
		t.Fatalf("Home platform = %q, %v", info.Platform, err)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		disks, err := s.LocalDisks()
		if err != nil || disks == nil || len(disks) != 0 {
			t.Fatalf("non-Windows disks = %+v, %v", disks, err)
		}
		if _, err := s.LocalDisk("C:\\"); err == nil {
			t.Fatal("unsupported platform metadata must be rejected")
		}
	}
}

func TestDiskRoot(t *testing.T) {
	for _, path := range []string{"C:\\", "c:\\", "Z:\\", "a:\\"} {
		root, err := diskRoot(path)
		if err != nil || root[0] < 'A' || root[0] > 'Z' || root[1:] != ":\\" {
			t.Fatalf("invalid normalized root %q: %v", root, err)
		}
	}
	for _, path := range []string{"", "C:", "C:/", "C:\\Users", "C:\\..\\", "\\\\server\\share\\", "/tmp", "1:\\", "[:\\", "C:\\\x00"} {
		if _, err := (&FileService{}).LocalDisk(path); err == nil {
			t.Fatalf("accepted non-root path %q", path)
		}
	}
}
