package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"xfile/internal/core"
)

// Each write closes its file, so exports are complete and Windows can remove old logs.
type systemLog struct {
	mu             sync.Mutex
	dir            string
	day            string
	now            func() time.Time
	captureCrashes bool
}

func systemLogDir(goos, home, cache string) string {
	switch goos {
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Logs", "XFile")
		}
	case "windows":
		// os.UserCacheDir resolves LOCALAPPDATA on Windows.
		if cache != "" {
			return filepath.Join(cache, "XFile", "Logs")
		}
	default:
		if cache != "" {
			return filepath.Join(cache, "XFile", "Logs")
		}
	}
	return ""
}

func newSystemLog() *systemLog {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	candidates := []string{systemLogDir(runtime.GOOS, home, cache)}
	if cache != "" {
		candidates = append(candidates, filepath.Join(cache, "XFile", "Logs"))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "XFile", "Logs"))
	var failures []string
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		writer := &systemLog{dir: dir, now: time.Now, captureCrashes: true}
		if _, err := writer.Write([]byte(time.Now().Format(time.RFC3339) + " level=INFO source=system message=started\n")); err != nil {
			failures = append(failures, err.Error())
			continue
		}
		if len(failures) > 0 {
			fmt.Fprintf(writer, "%s level=WARN source=system fallback=%q\n", time.Now().Format(time.RFC3339), strings.Join(failures, "; "))
		}
		return writer
	}
	fmt.Fprintln(os.Stderr, "XFile: system log unavailable:", strings.Join(failures, "; "))
	return nil
}

func logFileDate(name string) (string, bool) {
	if !strings.HasPrefix(name, "xfile-") || !strings.HasSuffix(name, ".log") {
		return "", false
	}
	date := strings.TrimSuffix(strings.TrimPrefix(name, "xfile-"), ".log")
	parsed, err := time.Parse("2006-01-02", date)
	return date, err == nil && parsed.Format("2006-01-02") == date
}

// Called with mu held. Only application-owned, dated regular log files are removed.
func (l *systemLog) clean(now time.Time) error {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return err
	}
	oldest := now.AddDate(0, 0, -2).Format("2006-01-02")
	for _, entry := range entries {
		date, owned := logFileDate(entry.Name())
		if !owned || date >= oldest {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(l.dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (l *systemLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.dir, 0700); err != nil {
		return 0, err
	}
	now := l.now()
	day := now.Format("2006-01-02")
	name := filepath.Join(l.dir, "xfile-"+day+".log")
	if info, err := os.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return 0, fmt.Errorf("system log is not a regular file: %s", name)
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	if l.day != day {
		if l.captureCrashes {
			// The runtime duplicates this descriptor and writes fatal goroutine crashes here.
			if err := debug.SetCrashOutput(file, debug.CrashOptions{}); err != nil {
				fmt.Fprintln(os.Stderr, "XFile: crash output:", err)
			}
		}
		if err := l.clean(now); err != nil {
			fmt.Fprintln(os.Stderr, "XFile: log cleanup:", err)
		} else {
			l.day = day
		}
	}
	n, err := file.Write(data)
	return n, firstError(err, file.Close())
}

func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// Stderr remains available even if the log directory becomes unwritable.
type logOutput struct{ log *systemLog }

func (w logOutput) Write(data []byte) (int, error) {
	_, _ = os.Stderr.Write(data)
	if w.log != nil {
		if _, err := w.log.Write(data); err != nil {
			fmt.Fprintln(os.Stderr, "XFile: cannot write system log:", err)
		}
	}
	return len(data), nil
}

func (l *systemLog) maintain(stop <-chan struct{}) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			l.mu.Lock()
			rotate := l.day != l.now().Format("2006-01-02")
			l.mu.Unlock()
			if rotate {
				if _, err := l.Write([]byte(l.now().Format(time.RFC3339) + " level=INFO source=system message=rotated\n")); err != nil {
					fmt.Fprintln(os.Stderr, "XFile: log rotation:", err)
				}
			}
		}
	}
}

func (l *systemLog) open(launch func(string) error) error {
	if err := os.MkdirAll(l.dir, 0700); err != nil {
		return err
	}
	return launch(l.dir)
}

func (s *FileService) RecordSystemLog(level, source, message, stack string) {
	if s.logger == nil {
		return
	}
	severity := slog.LevelError
	if level == "warning" {
		severity = slog.LevelWarn
	}
	// No file contents or API arguments are collected.
	s.logger.Log(nil, severity, message, "source", source, "stack", stack)
}

func (s *FileService) recordTaskErrors(task core.Task) {
	if task.Error != "" {
		s.RecordSystemLog("error", "task "+task.ID, task.Error, "")
	}
	for _, item := range task.Items {
		if item.Error != "" {
			s.RecordSystemLog("error", "task "+task.ID, item.Source+" -> "+item.Target+": "+item.Error, "")
		}
	}
	for _, item := range task.States {
		if item.Error != "" {
			s.RecordSystemLog("error", "task "+task.ID, item.Source+" -> "+item.Target+": "+item.Error, "")
		}
	}
}

func (s *FileService) OpenSystemLogs() error {
	if s.systemLog == nil {
		return fmt.Errorf("系统日志暂不可用，请重启应用后重试")
	}
	if s.app == nil {
		return fmt.Errorf("请在桌面客户端中打开系统日志")
	}
	return s.systemLog.open(s.app.Browser.OpenFile)
}
