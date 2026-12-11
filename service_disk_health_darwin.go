package main

/*
#cgo LDFLAGS: -framework Foundation -framework IOKit
#include <stdlib.h>
char *xfile_health_plist(const char *data, long length);
char *xfile_health_hardware(const char *bsd);
*/
import "C"
import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"time"
	"unsafe"
)

func healthPlist(ctx context.Context, args ...string) (map[string]interface{}, error) {
	b, e := exec.CommandContext(ctx, "/usr/sbin/diskutil", args...).Output()
	if e != nil {
		return nil, fmt.Errorf("系统磁盘接口读取失败：%w", e)
	}
	p := C.CBytes(b)
	defer C.free(p)
	j := C.xfile_health_plist((*C.char)(p), C.long(len(b)))
	if j == nil {
		return nil, fmt.Errorf("系统磁盘信息格式无效")
	}
	defer C.free(unsafe.Pointer(j))
	var m map[string]interface{}
	e = json.Unmarshal([]byte(C.GoString(j)), &m)
	return m, e
}
func healthString(m map[string]interface{}, key string) string { v, _ := m[key].(string); return v }

var healthBSD = regexp.MustCompile("^disk[0-9]+$")

func diskHealth(path string) (DiskHealthDetails, error) {
	r := DiskHealthDetails{Path: path, Devices: []DiskHealthDevice{}}
	if _, e := localDisk(path); e != nil {
		return r, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	info, e := healthPlist(ctx, "info", "-plist", path)
	if e != nil {
		return r, e
	}
	if healthString(info, "VirtualOrPhysical") == "Virtual" && healthString(info, "APFSContainerReference") == "" {
		r.Devices = append(r.Devices, DiskHealthDevice{Status: "unsupported", Message: "虚拟磁盘或映像不提供物理健康信息"})
		return r, nil
	}
	devices := []string{}
	if container := healthString(info, "APFSContainerReference"); container != "" {
		apfs, err := healthPlist(ctx, "apfs", "list", "-plist")
		if err != nil {
			return r, err
		}
		containers, _ := apfs["Containers"].([]interface{})
		for _, c := range containers {
			m, _ := c.(map[string]interface{})
			if healthString(m, "ContainerReference") != container {
				continue
			}
			stores, _ := m["PhysicalStores"].([]interface{})
			for _, s := range stores {
				store, _ := s.(map[string]interface{})
				id := healthString(store, "DeviceIdentifier")
				if id != "" {
					v, err := healthPlist(ctx, "info", "-plist", id)
					if err != nil {
						return r, err
					}
					devices = append(devices, healthString(v, "ParentWholeDisk"))
				}
			}
		}
	} else {
		whole := healthString(info, "ParentWholeDisk")
		if whole == "" {
			whole = healthString(info, "DeviceIdentifier")
		}
		devices = append(devices, whole)
	}
	seen := map[string]bool{}
	for _, id := range devices {
		if !healthBSD.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		d := DiskHealthDevice{Device: id, Status: "unsupported", Message: "macOS公开接口未提供可验证的详细健康计数", Fields: []DiskHealthField{}}
		v, err := healthPlist(ctx, "info", "-plist", id)
		if err != nil {
			d.Status = "error"
			d.Message = err.Error()
		} else {
			d.add("model", "型号", healthString(v, "MediaName"))
			d.add("smart", "SMART状态（系统报告）", healthString(v, "SMARTStatus"))
		}
		bsd := C.CString(id)
		j := C.xfile_health_hardware(bsd)
		C.free(unsafe.Pointer(bsd))
		if j != nil {
			var hw map[string]string
			json.Unmarshal([]byte(C.GoString(j)), &hw)
			C.free(unsafe.Pointer(j))
			d.add("serial", "序列号", hw["serial"])
			d.add("firmware", "固件版本", hw["firmware"])
		}
		r.Devices = append(r.Devices, d)
	}
	if len(r.Devices) == 0 {
		return r, fmt.Errorf("无法确认底层物理磁盘，未读取健康信息")
	}
	return r, nil
}
