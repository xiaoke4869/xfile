package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestDiskImageMetadataAndTargets(t *testing.T) {
	data := []byte(`<?xml version="1.0"?><plist version="1.0"><dict><key>images</key><array>
<dict><key>system-entities</key><array>
<dict><key>dev-entry</key><string>/dev/disk42</string></dict>
<dict><key>dev-entry</key><string>/dev/disk42s1</string><key>mount-point</key><string>/Volumes/安装 映像</string></dict>
<dict><key>mount-point</key><string>/Volumes/安装 映像</string></dict>
<dict><key>mount-point</key><string>/Volumes/Second</string></dict>
</array></dict>
<dict><key>system-entities</key><array><dict><key>dev-entry</key><string>/dev/disk43s1</string><key>mount-point</key><string>/Volumes/Invalid</string></dict></array></dict>
</array></dict></plist>`)
	images, err := parseDiskImages(data)
	want := []diskImage{{Device: "/dev/disk42", Paths: []string{"/Volumes/安装 映像", "/Volumes/Second"}}}
	if err != nil || !reflect.DeepEqual(images, want) {
		t.Fatalf("image metadata = %+v, %v", images, err)
	}
	for _, data := range [][]byte{nil, []byte("broken"), []byte(`<plist><dict><key>images</key><string>wrong type</string></dict></plist>`)} {
		if _, err := parseDiskImages(data); err == nil {
			t.Fatal("invalid image metadata accepted")
		}
	}
	disks := []Location{{Name: "Macintosh HD", Path: "/"}, {Name: "Installer", Path: "/Volumes/USB"}, {Name: "Image", Path: "/Volumes/安装 映像"}, {Name: "Second", Path: "/Volumes/Second"}}
	for _, path := range want[0].Paths {
		got, err := diskImageForPath(path, disks, images)
		if err != nil || !reflect.DeepEqual(got, want[0]) {
			t.Fatalf("valid target %q: %+v, %v", path, got, err)
		}
	}
	for _, path := range []string{"/", "", "relative", "-force", "/dev/disk42", "/Volumes/USB", "/Volumes/Second/", "/Volumes/Second/child", "/Volumes/Second-copy", "/Volumes/../Second", "/Volumes/Second\x00"} {
		if _, err := diskImageForPath(path, disks, images); err == nil {
			t.Fatalf("unsafe target accepted: %q", path)
		}
	}
	for _, device := range []string{"/dev/disk0s1", "-force", "/dev/disk42;echo", "disk42"} {
		if _, err := diskImageForPath("/Volumes/Second", disks, []diskImage{{Device: device, Paths: []string{"/Volumes/Second"}}}); err == nil {
			t.Fatalf("invalid device accepted: %q", device)
		}
	}
	if _, err := diskImageForPath("/Volumes/Second", disks, []diskImage{{Device: "/dev/disk0", Paths: []string{"/", "/Volumes/Second"}}}); err == nil {
		t.Fatal("image containing startup root accepted")
	}
	s := &FileService{fileOperationRunning: true}
	if _, err := s.EjectDiskImage("/Volumes/Second"); err == nil || !s.fileOperationRunning {
		t.Fatal("eject bypassed existing file operation")
	}
}

// Only creates and ejects its own disposable image; never ejects existing user volumes.
func TestEjectDiskImageNative(t *testing.T) {
	if os.Getenv("XFILE_TEST_EJECT_DISK_IMAGE") != "1" {
		t.Skip("set XFILE_TEST_EJECT_DISK_IMAGE=1 to create and eject a temporary test image")
	}
	dir := t.TempDir()
	source, mount, image := filepath.Join(dir, "source"), filepath.Join(dir, "mounted"), filepath.Join(dir, "test.dmg")
	for _, path := range []string{source, mount} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "sentinel.txt"), []byte("preserved"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if data, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput(); err != nil {
			t.Fatalf("hdiutil %s: %s: %v", args[0], data, err)
		}
	}
	run("create", "-srcfolder", source, "-volname", "XFile Eject Test", "-format", "UDZO", image)
	run("attach", "-noautoopen", "-readonly", "-mountpoint", mount, image)
	t.Cleanup(func() { _ = exec.Command("/usr/bin/hdiutil", "detach", mount).Run() })
	mount, _ = filepath.EvalSymlinks(mount)
	s := &FileService{}
	disks, err := s.LocalDisks()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, disk := range disks {
		if disk.Path == "/" && disk.DiskImage {
			t.Fatal("startup disk classified as an image")
		}
		if disk.Path == mount {
			found = disk.DiskImage
		}
	}
	if !found {
		t.Fatalf("temporary image not identified: %s, %+v", mount, disks)
	}
	held, err := os.Open(filepath.Join(mount, "sentinel.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := s.EjectDiskImage(mount); err == nil {
		t.Fatal("busy image unexpectedly ejected")
	}
	if data, err := os.ReadFile(filepath.Join(mount, "sentinel.txt")); err != nil || string(data) != "preserved" {
		t.Fatal("failed eject did not retain mounted file")
	}
	if s.fileOperationRunning {
		t.Fatal("operation lock remained set after failure")
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	removed, err := s.EjectDiskImage(mount)
	if err != nil || len(removed) != 1 || removed[0] != mount {
		t.Fatalf("eject = %v, %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(mount, "sentinel.txt")); !os.IsNotExist(err) {
		t.Fatalf("image still mounted: %v", err)
	}
	if info, err := os.Stat(image); err != nil || info.Size() == 0 {
		t.Fatal("source image removed")
	}
	if s.fileOperationRunning {
		t.Fatal("operation lock remained set after success")
	}
	if _, err := s.EjectDiskImage(mount); err == nil || !strings.Contains(err.Error(), "已移除") {
		t.Fatalf("removed image accepted: %v", err)
	}
}

func TestVisibleMacDisks(t *testing.T) {
	volumes := []macVolume{
		{Name: "Startup alias", Path: "/Volumes/Macintosh HD", ID: "startup", Local: true, Browsable: true},
		{Name: "Macintosh HD", Path: "/", ID: "startup", Local: true, Browsable: true},
		{Name: "Data", Path: "/System/Volumes/Data", ID: "data", Local: true, Browsable: false},
		{Name: "Preboot", Path: "/System/Volumes/Preboot", Local: true, Browsable: true, Hidden: true},
		{Name: "Shared", Path: "/Volumes/Shared", Browsable: true},
		{Name: "External", Path: "/Volumes/External", ID: "external", Local: true, Browsable: true},
		{Name: "External", Path: "/Volumes/External/", ID: "external", Local: true, Browsable: true},
		{Name: "USB", Path: "/Volumes/USB", Local: true, Browsable: true},
		{Name: "USB duplicate", Path: "/Volumes/USB", Local: true, Browsable: true},
		{Path: "/Volumes/Unnamed", Local: true, Browsable: true},
		{Name: "Invalid", Path: "relative", Local: true, Browsable: true},
		{Name: "Invalid", Path: "/Volumes/Bad\x00", Local: true, Browsable: true},
	}
	want := []Location{{Name: "Macintosh HD", Path: "/"}, {Name: "Unnamed", Path: "/Volumes/Unnamed"}, {Name: "External", Path: "/Volumes/External"}, {Name: "USB", Path: "/Volumes/USB"}}
	if got := visibleMacDisks(volumes); !reflect.DeepEqual(got, want) {
		t.Fatalf("visible volumes = %+v, want %+v", got, want)
	}
	if got := visibleMacDisks(nil); got == nil || len(got) != 0 {
		t.Fatalf("empty volumes = %+v", got)
	}
	if got := visibleMacDisks([]macVolume{{Path: "/", Local: true, Browsable: true}}); len(got) != 1 || got[0].Name != "本地磁盘" {
		t.Fatalf("missing volume name must use a generic fallback: %+v", got)
	}
}

// Explicit opt-in for a read-only native check outside environments that block volume enumeration.
func TestMacLocalDisksNative(t *testing.T) {
	if os.Getenv("XFILE_TEST_LOCAL_DISKS") != "1" {
		t.Skip("set XFILE_TEST_LOCAL_DISKS=1 to read actual mounted disks")
	}
	s := &FileService{}
	disks, err := s.LocalDisks()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	rootCount := 0
	for _, disk := range disks {
		if disk.Path == "/" {
			rootCount++
			if disk.DiskImage {
				t.Fatal("startup disk classified as a disk image")
			}
		}
		if disk.Name == "" || seen[disk.Path] {
			t.Fatalf("invalid or duplicate volume: %+v", disk)
		}
		seen[disk.Path] = true
		detail, err := s.LocalDisk(disk.Path)
		if err != nil || detail.Path != disk.Path || detail.Name == "" {
			t.Fatalf("volume detail: %+v, %v", detail, err)
		}
		if !detail.CapacityKnown || detail.TotalBytes == 0 || detail.FreeBytes > detail.TotalBytes {
			t.Fatalf("invalid capacity: %+v", detail)
		}
		t.Logf("%s (%s): image=%t free=%d total=%d", detail.Name, detail.Path, disk.DiskImage, detail.FreeBytes, detail.TotalBytes)
	}
	if rootCount != 1 {
		t.Fatalf("startup disk appeared %d times: %+v", rootCount, disks)
	}
	root, err := s.LocalDisk("/")
	if err != nil {
		t.Fatal(err)
	}
	var stats syscall.Statfs_t
	if err := syscall.Statfs("/", &stats); err != nil {
		t.Fatal(err)
	}
	if total := stats.Blocks * uint64(stats.Bsize); root.TotalBytes != total {
		t.Fatalf("root total=%d, statfs=%d", root.TotalBytes, total)
	}
	for _, path := range []string{"/tmp", "/System/Volumes/Data", "/Volumes/does-not-exist", "/Volumes/../", "C:\\", "", "/\x00"} {
		if _, err := s.LocalDisk(path); err == nil {
			t.Fatalf("accepted non-visible disk root %q", path)
		}
	}
}
