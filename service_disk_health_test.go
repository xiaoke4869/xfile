package main

import (
	"encoding/binary"
	"testing"
)

func TestNVMeHealth(t *testing.T) {
	b := make([]byte, 512)
	binary.LittleEndian.PutUint16(b[1:], 300)
	b[5] = 150
	b[0] = 0x84
	b[32] = 1
	b[47] = 1
	d := DiskHealthDevice{}
	if e := parseNVMeHealth(b, &d); e != nil {
		t.Fatal(e)
	}
	values := map[string]string{}
	for _, f := range d.Fields {
		values[f.Key] = f.Value
	}
	for key, want := range map[string]string{"temperature": "26.85 °C", "used": "150%", "hours": "0", "unsafe": "0", "read": "680564733841876926926749214863536423424000 B"} {
		if values[key] != want {
			t.Errorf("%s=%s want %s", key, values[key], want)
		}
	}
	if values["warning"] != "可靠性下降；未知告警位 0x80" {
		t.Fatal(values["warning"])
	}
	if parseNVMeHealth(b[:511], &d) == nil {
		t.Fatal("accepted short log")
	}
	d = DiskHealthDevice{}
	parseNVMeHealth(make([]byte, 512), &d)
	for _, f := range d.Fields {
		if f.Key == "temperature" {
			t.Fatal("zero Kelvin is unavailable")
		}
	}
}
