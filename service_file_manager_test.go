package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOpenInFileManagerCommands(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "中文 file.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, platform string
		reveal         bool
		wantName       string
		wantArgs       []string
	}{
		{"macOS opens containing directory", "darwin", false, "open", []string{dir}},
		{"macOS reveals item", "darwin", true, "open", []string{"-R", file}},
		{"Windows opens containing directory", "windows", false, "explorer.exe", []string{dir}},
		{"Windows reveals item", "windows", true, "explorer.exe", []string{"/select," + file}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var gotName string
			var gotArgs []string
			err := openInFileManager(file, test.reveal, test.platform, func(name string, args ...string) error {
				gotName, gotArgs = name, args
				return nil
			})
			if err != nil || gotName != test.wantName || !reflect.DeepEqual(gotArgs, test.wantArgs) {
				t.Fatalf("command = %q %q, error = %v", gotName, gotArgs, err)
			}
		})
	}
	called := false
	if err := openInFileManager(file, false, "linux", func(string, ...string) error { called = true; return nil }); err == nil || called {
		t.Fatal("unsupported platform launched a file manager")
	}
	if err := openInFileManager("relative.txt", false, "darwin", func(string, ...string) error { called = true; return nil }); err == nil || called {
		t.Fatal("relative path launched a file manager")
	}
}
