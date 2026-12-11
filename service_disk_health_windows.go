package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"strings"
)

func healthFailure(d *DiskHealthDevice, err error) {
	d.Status = "error"
	d.Message = "读取失败：" + err.Error()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		d.Status = "permission"
		d.Message = "权限不足，无法读取物理磁盘"
	} else if errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		d.Status = "unsupported"
		d.Message = "设备或驱动不支持健康信息透传（USB、RAID或非NVMe设备可能不支持）"
	}
}
func healthHandle(path string) (windows.Handle, error) {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return 0, e
	}
	return windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}
func healthIO(h windows.Handle, code uint32, in, out []byte) (uint32, error) {
	var n uint32
	var p *byte
	if len(in) > 0 {
		p = &in[0]
	}
	err := windows.DeviceIoControl(h, code, p, uint32(len(in)), &out[0], uint32(len(out)), &n, nil)
	return n, err
}
func diskHealth(path string) (DiskHealthDetails, error) {
	root, err := diskRoot(path)
	r := DiskHealthDetails{Path: root, Devices: []DiskHealthDevice{}}
	if err != nil {
		return r, err
	}
	h, err := healthHandle("\\\\.\\" + root[:2])
	if err != nil {
		return r, err
	}
	defer windows.CloseHandle(h)
	// VOLUME_DISK_EXTENTS: DWORD count, then 8-byte aligned DISK_EXTENT entries.
	out := make([]byte, 65536)
	n, err := healthIO(h, 0x00560000, nil, out)
	if err != nil {
		return r, fmt.Errorf("无法映射物理磁盘：%w", err)
	}
	if n < 8 {
		return r, fmt.Errorf("物理磁盘映射无效")
	}
	count := binary.LittleEndian.Uint32(out)
	if count == 0 || uint64(count) > uint64(n-8)/24 {
		return r, fmt.Errorf("物理磁盘映射无效")
	}
	seen := map[uint32]bool{}
	for i := uint32(0); i < count; i++ {
		number := binary.LittleEndian.Uint32(out[8+i*24:])
		if seen[number] {
			continue
		}
		seen[number] = true
		r.Devices = append(r.Devices, readWindowsHealth(number))
	}
	return r, nil
}
func descriptorText(b []byte, offset uint32) string {
	if offset < 36 || uint64(offset) >= uint64(len(b)) {
		return ""
	}
	v := b[offset:]
	for i, c := range v {
		if c == 0 {
			return strings.TrimSpace(string(v[:i]))
		}
	}
	return ""
}
func readWindowsHealth(number uint32) DiskHealthDevice {
	d := DiskHealthDevice{Device: fmt.Sprintf("PhysicalDrive%d", number), Status: "unsupported", Fields: []DiskHealthField{}}
	h, err := healthHandle("\\\\.\\" + d.Device)
	if err != nil {
		healthFailure(&d, err)
		return d
	}
	defer windows.CloseHandle(h)
	query := make([]byte, 12)
	out := make([]byte, 65536)
	if n, e := healthIO(h, 0x002d1400, query, out); e == nil && n >= 36 {
		b := out[:n]
		for _, f := range []struct {
			key, label string
			offset     int
		}{{"model", "型号", 16}, {"firmware", "固件版本", 20}, {"serial", "序列号", 24}} {
			d.add(f.key, f.label, descriptorText(b, binary.LittleEndian.Uint32(b[f.offset:])))
		}
	}
	// STORAGE_PROPERTY_QUERY + STORAGE_PROTOCOL_SPECIFIC_DATA (40 bytes) + health log.
	query = make([]byte, 8+40+512)
	put := func(off int, v uint32) { binary.LittleEndian.PutUint32(query[off:], v) }
	put(0, 50)
	put(8, 3)
	put(12, 2)
	put(16, 2)
	put(24, 40)
	put(28, 512)
	n, e := healthIO(h, 0x002d1400, query, query)
	if e != nil {
		healthFailure(&d, e)
		return d
	}
	if n < 48 || binary.LittleEndian.Uint32(query[0:]) != 48 || binary.LittleEndian.Uint32(query[4:]) < 48 || binary.LittleEndian.Uint32(query[8:]) != 3 || binary.LittleEndian.Uint32(query[12:]) != 2 {
		d.Status = "error"
		d.Message = "原生接口返回了无效的协议描述"
		return d
	}
	offset := uint64(binary.LittleEndian.Uint32(query[24:]))
	length := uint64(binary.LittleEndian.Uint32(query[28:]))
	if offset < 40 || length < 512 || 8+offset+length > uint64(n) {
		d.Status = "error"
		d.Message = "原生接口返回的健康日志不完整"
		return d
	}
	if err := parseNVMeHealth(query[8+offset:8+offset+512], &d); err != nil {
		healthFailure(&d, err)
	}
	return d
}
