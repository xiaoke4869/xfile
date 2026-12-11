//go:build !windows && !darwin

package main

func diskHealth(path string) (DiskHealthDetails, error) {
	return DiskHealthDetails{Path: path, Devices: []DiskHealthDevice{{Status: "unsupported", Message: "此系统不支持原生磁盘健康查询", Fields: []DiskHealthField{}}}}, nil
}
