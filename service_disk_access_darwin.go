package main

/*
#cgo LDFLAGS: -framework AppKit
int xfile_disk_access_guide_seen(void);
void xfile_mark_disk_access_guide_seen(void);
int xfile_open_disk_access_settings(void);
*/
import "C"

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// This preference tracks onboarding only. It cannot tell us the user's TCC decision.
func shouldShowDiskAccessGuide() bool {
	return C.xfile_disk_access_guide_seen() == 0
}

func (s *FileService) FinishDiskAccessGuide(openSettings bool) error {
	if openSettings {
		if s.app == nil || !application.InvokeSyncWithResult(func() bool {
			return C.xfile_open_disk_access_settings() != 0
		}) {
			return errors.New("无法打开系统设置，请手动前往或重试")
		}
	}
	C.xfile_mark_disk_access_guide_seen()
	return nil
}
