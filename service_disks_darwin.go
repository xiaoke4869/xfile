package main

/*
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
char *xfile_volume_locations(void);
char *xfile_volume_details(const char *path);
char *xfile_disk_images(const char *plist, long length);
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unsafe"
)

func localDiskImages() ([]diskImage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "info", "-plist").Output()
	if err != nil {
		return nil, fmt.Errorf("无法读取磁盘映像信息：%w", err)
	}
	return parseDiskImages(data)
}

func parseDiskImages(data []byte) ([]diskImage, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("磁盘映像信息为空")
	}
	input := C.CBytes(data)
	defer C.free(input)
	output := C.xfile_disk_images((*C.char)(input), C.long(len(data)))
	if output == nil {
		return nil, fmt.Errorf("磁盘映像信息无效")
	}
	defer C.free(unsafe.Pointer(output))
	var images []diskImage
	err := json.Unmarshal([]byte(C.GoString(output)), &images)
	return images, err
}

var imageDevicePattern = regexp.MustCompile(`^/dev/disk[0-9]+$`)

func diskImageForPath(path string, disks []Location, images []diskImage) (diskImage, error) {
	if path == "/" || !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
		return diskImage{}, fmt.Errorf("无效的磁盘映像挂载路径")
	}
	visible := false
	for _, disk := range disks {
		visible = visible || disk.Path == path
	}
	if visible {
		for _, image := range images {
			if !imageDevicePattern.MatchString(image.Device) {
				continue
			}
			for _, mount := range image.Paths {
				if mount == "/" { // Never detach an image containing the startup root.
					return diskImage{}, fmt.Errorf("不能推出系统启动卷")
				}
			}
			for _, mount := range image.Paths {
				if mount == path {
					return image, nil
				}
			}
		}
	}
	return diskImage{}, fmt.Errorf("目标不是可推出的磁盘映像，或已移除")
}

func ejectLocalDiskImage(path string) ([]string, error) {
	disks, err := localDisks()
	if err != nil {
		return nil, err
	}
	images, err := localDiskImages()
	if err != nil {
		return nil, err
	}
	image, err := diskImageForPath(path, disks, images)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var message bytes.Buffer
	command := exec.CommandContext(ctx, "/usr/bin/hdiutil", "detach", image.Device)
	command.Stderr = &message
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("推出等待超时，请刷新磁盘列表后重试")
		}
		reason := strings.TrimSpace(message.String())
		if reason == "" {
			reason = err.Error()
		}
		return nil, fmt.Errorf("磁盘可能正被占用或权限不足：%s", reason)
	}
	return image.Paths, nil
}

type macVolume struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	ID        string `json:"id"`
	Local     bool   `json:"local"`
	Browsable bool   `json:"browsable"`
	Hidden    bool   `json:"hidden"`
}

func visibleMacDisks(volumes []macVolume) []Location {
	// Prefer the startup root over any alias with the same volume UUID.
	sort.SliceStable(volumes, func(i, j int) bool {
		if volumes[i].Path == "/" || volumes[j].Path == "/" {
			return volumes[i].Path == "/" && volumes[j].Path != "/"
		}
		if volumes[i].Name != volumes[j].Name {
			return volumes[i].Name < volumes[j].Name
		}
		return volumes[i].Path < volumes[j].Path
	})
	disks := []Location{}
	paths, ids := map[string]bool{}, map[string]bool{}
	for _, volume := range volumes {
		if !volume.Local || !volume.Browsable || volume.Hidden || !filepath.IsAbs(volume.Path) || strings.ContainsRune(volume.Path, 0) {
			continue
		}
		path := filepath.Clean(volume.Path)
		if paths[path] || volume.ID != "" && ids[volume.ID] {
			continue
		}
		name := volume.Name
		if name == "" {
			name = filepath.Base(path)
			if path == "/" {
				name = "本地磁盘"
			}
		}
		disks = append(disks, Location{Name: name, Path: path})
		paths[path] = true
		if volume.ID != "" {
			ids[volume.ID] = true
		}
	}
	return disks
}

func localDisks() ([]Location, error) {
	data := C.xfile_volume_locations()
	if data == nil {
		return nil, fmt.Errorf("无法读取本地磁盘")
	}
	defer C.free(unsafe.Pointer(data))
	var volumes []macVolume
	if err := json.Unmarshal([]byte(C.GoString(data)), &volumes); err != nil {
		return nil, err
	}
	return visibleMacDisks(volumes), nil
}

func localDisk(path string) (LocalDiskDetails, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
		return LocalDiskDetails{}, fmt.Errorf("invalid disk root")
	}
	disks, err := localDisks()
	if err != nil {
		return LocalDiskDetails{}, err
	}
	for _, disk := range disks {
		if disk.Path != path {
			continue
		}
		root := C.CString(path)
		defer C.free(unsafe.Pointer(root))
		data := C.xfile_volume_details(root)
		if data == nil {
			return LocalDiskDetails{}, fmt.Errorf("磁盘已移除或无法读取")
		}
		defer C.free(unsafe.Pointer(data))
		detail := LocalDiskDetails{}
		if err := json.Unmarshal([]byte(C.GoString(data)), &detail); err != nil {
			return LocalDiskDetails{}, err
		}
		if detail.Name == "" {
			detail.Name = disk.Name
		}
		return detail, nil
	}
	return LocalDiskDetails{}, fmt.Errorf("磁盘已移除或不可用")
}
