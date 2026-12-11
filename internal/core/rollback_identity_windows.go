package core

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func rollbackIdentity(path string, _ os.FileInfo) (string, error) {
	name, err := windows.UTF16PtrFromString(longPath(path))
	if err != nil {
		return "", err
	}
	handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(handle, &info); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d:%d", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func rollbackDirectoryAccess(path string) error {
	name, err := windows.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	// Directory access bits from WinNT.h; x/sys exposes only their file aliases.
	const fileDeleteChild = 0x0040
	handle, err := windows.CreateFile(name, windows.FILE_WRITE_DATA|windows.FILE_APPEND_DATA|fileDeleteChild, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}
