package main

import (
	"os"
	"testing"
)

func TestDiskHealthNativeMac(t *testing.T) {
	if os.Getenv("XFILE_TEST_DISK_HEALTH") != "1" {
		t.Skip("opt-in read-only hardware query")
	}
	detail, err := diskHealth("/")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Devices) == 0 {
		t.Fatal("no mapped devices")
	}
	for _, device := range detail.Devices {
		if !healthBSD.MatchString(device.Device) {
			t.Fatal("invalid physical mapping")
		}
		t.Logf("device=%s status=%s fields=%d", device.Device, device.Status, len(device.Fields))
	}
}
