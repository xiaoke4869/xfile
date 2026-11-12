package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSystemLogDirectories(t *testing.T) {
	root := t.TempDir()
	home, cache := filepath.Join(root, "用户"), filepath.Join(root, "Local AppData")
	if got := systemLogDir("darwin", home, cache); got != filepath.Join(home, "Library", "Logs", "XFile") {
		t.Fatal(got)
	}
	if got := systemLogDir("windows", home, cache); got != filepath.Join(cache, "XFile", "Logs") || strings.Contains(got, "Library") {
		t.Fatal(got)
	}
	if got := systemLogDir("windows", home, ""); got != "" {
		t.Fatal("missing Windows base must use fallback, not macOS path:", got)
	}
}

func TestSystemLogRetention(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 7, 23, 59, 0, 0, time.FixedZone("local", 8*60*60))
	l := &systemLog{dir: dir, now: func() time.Time { return now }}
	for _, date := range []string{"2026-11-04", "2026-11-05", "2026-11-06"} {
		if err := os.WriteFile(filepath.Join(dir, "xfile-"+date+".log"), []byte(date), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"notes.log", "xfile-invalid.log", "summary.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "xfile-2026-11-01.log"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(outside, []byte("do not touch"), 0600); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(outside, filepath.Join(dir, "xfile-2026-11-02.log")) == nil
	logger := slog.New(slog.NewTextHandler(l, nil))
	s := &FileService{systemLog: l, logger: logger}
	raw := `RuntimeError: open C:\Users\用户\目录: access is denied`
	s.RecordSystemLog("warning", "test", raw, "stack details")
	if _, err := os.Stat(filepath.Join(dir, "xfile-2026-11-04.log")); !os.IsNotExist(err) {
		t.Fatal("expired log remains", err)
	}
	for _, name := range []string{"xfile-2026-11-05.log", "xfile-2026-11-06.log", "notes.log", "xfile-invalid.log", "summary.json", "xfile-2026-11-01.log"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Fatal(name, err)
		}
	}
	if linked {
		if _, err := os.Lstat(filepath.Join(dir, "xfile-2026-11-02.log")); err != nil {
			t.Fatal("removed symlink", err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "xfile-2026-11-07.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "level=WARN") || !strings.Contains(string(data), "RuntimeError") || !strings.Contains(string(data), "stack details") {
		t.Fatal(string(data))
	}
	now = now.Add(2 * time.Minute)
	if _, err = l.Write([]byte("next day\n")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "xfile-2026-11-05.log")); !os.IsNotExist(err) {
		t.Fatal("cross-day cleanup failed", err)
	}
	if _, err = os.Stat(filepath.Join(dir, "xfile-2026-11-08.log")); err != nil {
		t.Fatal("cross-day rotation failed", err)
	}
	if err = (&FileService{}).OpenSystemLogs(); err == nil {
		t.Fatal("missing logger must report unavailable")
	}

}

func TestSystemLogConcurrentAndWriteFailure(t *testing.T) {
	l := &systemLog{dir: t.TempDir(), now: time.Now}
	var group sync.WaitGroup
	for i := range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := range 10 {
				if _, err := fmt.Fprintf(l, "entry %d %d\n", i, j); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	group.Wait()
	data, err := os.ReadFile(filepath.Join(l.dir, "xfile-"+time.Now().Format("2006-01-02")+".log"))
	if err != nil || strings.Count(string(data), "\n") != 200 {
		t.Fatal("lost log records", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err = os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	l.dir = file
	if _, err = l.Write([]byte("failure")); err == nil {
		t.Fatal("write failure hidden")
	}
	// The public logger falls back to stderr without retrying/recursing.
	if _, err = (logOutput{l}).Write([]byte("expected log write failure\n")); err != nil {
		t.Fatal(err)
	}
}

func TestSystemLogOpensActualDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "回退位置", "System Logs")
	l := &systemLog{dir: dir, now: time.Now}
	opened := ""
	launch := func(target string) error {
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			t.Fatalf("log directory not ready: %v", err)
		}
		opened = target
		return nil
	}
	if err := l.open(launch); err != nil || opened != dir {
		t.Fatal("did not open actual directory", opened, err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := l.open(launch); err != nil {
		t.Fatal("deleted directory was not recreated", err)
	}
	unavailable := errors.New("file manager unavailable")
	if err := l.open(func(string) error { return unavailable }); !errors.Is(err, unavailable) {
		t.Fatal("launch failure was hidden", err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	opened = ""
	if err := l.open(launch); err == nil || opened != "" {
		t.Fatal("invalid directory launched file manager", err)
	}
}

func TestSystemLogCapturesFatalGoroutine(t *testing.T) {
	if dir := os.Getenv("XFILE_TEST_CRASH_LOG"); dir != "" {
		l := &systemLog{dir: dir, now: time.Now, captureCrashes: true}
		if _, err := l.Write([]byte("crash test started\n")); err != nil {
			panic(err)
		}
		go func() { panic("xfile crash capture test") }()
		select {}
	}
	dir := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestSystemLogCapturesFatalGoroutine$")
	command.Env = append(os.Environ(), "XFILE_TEST_CRASH_LOG="+dir)
	if err := command.Run(); err == nil {
		t.Fatal("crash subprocess unexpectedly succeeded")
	}
	data, err := os.ReadFile(filepath.Join(dir, "xfile-"+time.Now().Format("2006-01-02")+".log"))
	if err != nil || !strings.Contains(string(data), "panic: xfile crash capture test") || !strings.Contains(string(data), "goroutine") {
		t.Fatal("fatal crash stack was not persisted", string(data), err)
	}
}
