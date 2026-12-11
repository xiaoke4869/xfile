package main

import (
	"encoding/binary"
	"fmt"
	"math/big"
)

type DiskHealthField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}
type DiskHealthDevice struct {
	Device  string            `json:"device"`
	Status  string            `json:"status"`
	Message string            `json:"message"`
	Fields  []DiskHealthField `json:"fields"`
}
type DiskHealthDetails struct {
	Path    string             `json:"path"`
	Devices []DiskHealthDevice `json:"devices"`
}

func (s *FileService) DiskHealth(path string) (DiskHealthDetails, error) { return diskHealth(path) }
func (d *DiskHealthDevice) add(key, label, value string) {
	if value != "" {
		d.Fields = append(d.Fields, DiskHealthField{key, label, value})
	}
}

// Transport 128-bit counters as strings to preserve precision in JavaScript.
func nvmeCounter(b []byte, multiplier int64) string {
	v := make([]byte, len(b))
	for i := range b {
		v[len(b)-1-i] = b[i]
	}
	n := new(big.Int).SetBytes(v)
	return n.Mul(n, big.NewInt(multiplier)).String()
}
func parseNVMeHealth(b []byte, d *DiskHealthDevice) error {
	if len(b) < 512 {
		return fmt.Errorf("NVMe健康日志长度不足")
	}
	if k := binary.LittleEndian.Uint16(b[1:3]); k > 0 {
		d.add("temperature", "当前温度", fmt.Sprintf("%.2f °C", float64(k)-273.15))
	}
	d.add("used", "寿命已消耗（厂商估计）", fmt.Sprintf("%d%%", b[5]))
	d.add("read", "累计主机读取", nvmeCounter(b[32:48], 512000)+" B")
	d.add("written", "累计主机写入", nvmeCounter(b[48:64], 512000)+" B")
	for _, f := range []struct {
		key, label string
		offset     int
	}{{"cycles", "通电次数", 112}, {"hours", "通电时间（小时）", 128}, {"unsafe", "异常断电次数", 144}, {"errors", "介质与数据完整性错误", 160}, {"logs", "错误日志条目数", 176}} {
		d.add(f.key, f.label, nvmeCounter(b[f.offset:f.offset+16], 1))
	}
	d.add("spare", "可用备用空间", fmt.Sprintf("%d%%（阈值 %d%%）", b[3], b[4]))
	d.add("warm", "警告温度累计时间", fmt.Sprintf("%d 分钟", binary.LittleEndian.Uint32(b[192:196])))
	d.add("hot", "临界温度累计时间", fmt.Sprintf("%d 分钟", binary.LittleEndian.Uint32(b[196:200])))
	warnings := []string{"备用空间不足", "温度超限", "可靠性下降", "介质只读", "易失性备份故障", "持久内存区域异常"}
	warning := "无关键告警（设备报告）"
	if b[0] != 0 {
		warning = ""
		for i, s := range warnings {
			if b[0]&(1<<i) != 0 {
				if warning != "" {
					warning += "；"
				}
				warning += s
			}
		}
		if b[0]&0xc0 != 0 {
			warning += fmt.Sprintf("；未知告警位 0x%02X", b[0]&0xc0)
		}
	}
	d.add("warning", "关键告警", warning)
	d.Status = "ready"
	return nil
}
