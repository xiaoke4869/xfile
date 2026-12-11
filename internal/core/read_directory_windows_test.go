package core

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestReadDirectoryWindowsListOnlyPermission(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "文件.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// Restrict only this temporary fixture; restore full access before TempDir cleanup.
	setRights := func(rights string) error {
		sd, err := windows.SecurityDescriptorFromString("D:P(A;;" + rights + ";;;" + user.User.Sid.String() + ")")
		if err != nil {
			return err
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			return err
		}
		return windows.SetNamedSecurityInfo(root, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	}
	t.Cleanup(func() {
		if err := setRights("FA"); err != nil {
			t.Errorf("restore fixture permissions: %v", err)
		}
	})
	if err = setRights("0x1"); err != nil { // FILE_LIST_DIRECTORY only, no GENERIC_READ.
		t.Fatal(err)
	}
	if _, err = os.ReadDir(root); !os.IsPermission(err) {
		t.Fatalf("fixture must reproduce standard reader's access denial: %v", err)
	}
	entries, err := ReadDirectory(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "文件.txt" {
		t.Fatalf("list-only directory: %v, %v", entries, err)
	}
	info, err := entries[0].Info()
	if err != nil || info.Size() != 5 || info.IsDir() {
		t.Fatalf("enumerated metadata: %v, %v", info, err)
	}
	if err = setRights("RC"); err != nil { // No right to list directory contents.
		t.Fatal(err)
	}
	if _, err = ReadDirectory(root); !os.IsPermission(err) {
		t.Fatalf("directory access denial hidden: %v", err)
	}
}
