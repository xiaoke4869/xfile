package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Match whole absolute paths; a directory called Windows inside a project is
// unrelated to the actual Windows directory. No file-system IO occurs here.
func skipPathKey(p, platform string) string {
	if platform == "windows" {
		p = strings.ReplaceAll(p, `\`, "/")
		p = strings.TrimPrefix(p, "//?/")
		return strings.ToLower(path.Clean(p))
	}
	p = path.Clean(p)
	if platform == "darwin" {
		const data = "/System/Volumes/Data"
		if p == data {
			p = "/"
		} else if strings.HasPrefix(p, data+"/") {
			p = strings.TrimPrefix(p, data)
		}
		for _, alias := range []string{"/etc", "/tmp", "/var"} {
			if p == alias || strings.HasPrefix(p, alias+"/") {
				p = "/private" + p
				break
			}
		}
	}
	return p
}
func skipContains(root, p string) bool {
	return root == p || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
}

type skipMatcher struct {
	paths []string
}

func (m *skipMatcher) matches(p string) bool {
	if m == nil {
		return false
	}
	p = skipPathKey(p, runtime.GOOS)
	// Walk the path's ancestors in a sorted set, independent of rule count.
	for {
		if _, ok := slices.BinarySearch(m.paths, p); ok {
			return true
		}
		next := path.Dir(p)
		if next == p || next == "." {
			return false
		}
		p = next
	}
}
func preset(path string, enabled bool) SkipRule {
	return SkipRule{ID: rootID("preset:" + skipPathKey(path, runtime.GOOS)), Path: path, Enabled: enabled, Preset: true}
}
func (e *Engine) skipConfigPath() string { return e.config + ".skips.json" }
func (e *Engine) loadSkips() {
	e.skipConfig = SkipConfiguration{Paths: []string{}, Overrides: map[string]bool{}}
	f, err := os.Open(e.skipConfigPath())
	if err == nil {
		defer f.Close()
		decoder := json.NewDecoder(io.LimitReader(f, (64<<10)+1))
		info, statErr := f.Stat()
		if statErr != nil {
			err = statErr
		} else if info.Size() > 64<<10 {
			err = errors.New("跳过目录配置过大")
		} else {
			var config SkipConfiguration
			err = decoder.Decode(&config)
			if err == nil {
				var extra any
				if decoder.Decode(&extra) != io.EOF {
					err = errors.New("跳过目录配置包含多余数据")
				}
			}
			if err == nil {
				config, err = validateSkipConfiguration(config, false)
			}
			if err == nil {
				e.skipConfig = config
			}
		}
	}
	if err != nil && !os.IsNotExist(err) {
		e.skipConfigError = fmt.Sprintf("读取跳过目录失败，请在设置中检查并重新保存：%v", err)
	}
	e.updateSkipMatcherLocked(nil)
}
func validateSkipConfiguration(config SkipConfiguration, resolve bool) (SkipConfiguration, error) {
	if len(config.Paths) > 256 || len(config.Overrides) > 256 {
		return config, errors.New("最多配置 256 个跳过目录")
	}
	out := SkipConfiguration{Paths: []string{}, Overrides: map[string]bool{}}
	for _, p := range config.Paths {
		if strings.TrimSpace(p) == "" || !filepath.IsAbs(p) || strings.ContainsRune(p, '\x00') || len(p) > 32768 || resolve && networkPath(p) {
			return out, errors.New("跳过目录必须为本地绝对目录路径")
		}
		p = filepath.Clean(p)
		if resolve {
			actual, err := filepath.EvalSymlinks(p)
			if err == nil {
				info, err := os.Stat(actual)
				if err != nil {
					return out, err
				}
				if !info.IsDir() {
					return out, errors.New("跳过路径必须为目录")
				}
				p = actual
			} else if !os.IsNotExist(err) {
				return out, err
			}
		}
		key := skipPathKey(p, runtime.GOOS)
		covered := false
		for _, other := range out.Paths {
			if skipContains(skipPathKey(other, runtime.GOOS), key) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		out.Paths = slices.DeleteFunc(out.Paths, func(other string) bool { return skipContains(key, skipPathKey(other, runtime.GOOS)) })
		out.Paths = append(out.Paths, p)
	}
	for id, enabled := range config.Overrides {
		if len(id) != 24 {
			return out, errors.New("预置跳过目录标识无效")
		}
		out.Overrides[id] = enabled
	}
	return out, nil
}
func cloneSkipConfiguration(c SkipConfiguration) SkipConfiguration {
	out := SkipConfiguration{Paths: append([]string{}, c.Paths...), Overrides: map[string]bool{}}
	for id, enabled := range c.Overrides {
		out.Overrides[id] = enabled
	}
	return out
}
func (e *Engine) updateSkipMatcherLocked(roots []Root) {
	rules := defaultSkipRules(roots)
	seen := map[string]bool{}
	e.skipRules = []SkipRule{}
	paths := []string{skipPathKey(e.cache, runtime.GOOS)}
	if e.indexPath != "" {
		paths = append(paths, skipPathKey(filepath.Dir(e.indexPath), runtime.GOOS))
	}
	for _, r := range rules {
		if r.Path == "" || !filepath.IsAbs(r.Path) || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		if enabled, ok := e.skipConfig.Overrides[r.ID]; ok {
			r.Enabled = enabled
		}
		e.skipRules = append(e.skipRules, r)
		if r.Enabled {
			paths = append(paths, skipPathKey(r.Path, runtime.GOOS))
		}
	}
	for _, p := range e.skipConfig.Paths {
		e.skipRules = append(e.skipRules, SkipRule{ID: rootID("custom:" + p), Path: p, Enabled: true})
		paths = append(paths, skipPathKey(p, runtime.GOOS))
	}
	slices.Sort(paths)
	e.skipPaths.Store(&skipMatcher{paths: slices.Compact(paths)})
}
func (e *Engine) isSkipped(p string) bool { return e.skipPaths.Load().matches(p) }
func (e *Engine) SaveSkips(config SkipConfiguration) error {
	e.configureMu.Lock()
	defer e.configureMu.Unlock()
	return e.saveSkips(config, true)
}
func (e *Engine) SkipDirectory(p string) error {
	e.configureMu.Lock()
	defer e.configureMu.Unlock()
	e.mu.Lock()
	config := cloneSkipConfiguration(e.skipConfig)
	configError := e.skipConfigError
	allowed := false
	for _, r := range e.roots {
		if skipContains(skipPathKey(r.Path, runtime.GOOS), skipPathKey(p, runtime.GOOS)) {
			allowed = true
			break
		}
	}
	e.mu.Unlock()
	if configError != "" {
		return errors.New(configError)
	}
	if !allowed {
		return errors.New("只能跳过已配置索引范围内的目录")
	}
	config.Paths = append(config.Paths, p)
	return e.saveSkips(config, false)
}
func (e *Engine) saveSkips(config SkipConfiguration, resolve bool) error {
	config, err := validateSkipConfiguration(config, resolve)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrCancelled
	}
	old := e.skipPaths.Load()
	e.mu.Unlock()
	if err := saveConfig(e.skipConfigPath(), config); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrCancelled
	}
	e.skipConfig = config
	e.skipConfigError = ""
	roots := make([]Root, 0, len(e.roots))
	for _, r := range e.roots {
		roots = append(roots, r.Root)
	}
	e.updateSkipMatcherLocked(roots)
	next := e.skipPaths.Load()
	// Never continue collecting from a newly excluded subtree. Already
	// displayed results remain a fixed snapshot until the next scan.
	if e.large != nil && !slices.Equal(old.paths, next.paths) {
		job := e.large.job
		job.mu.Lock()
		job.monitored = false
		job.cancel()
		if !job.complete {
			job.stopped = true
			job.complete = true
			job.revision++
			job.problem = "跳过目录已变更，请重新扫描"
		}
		job.mu.Unlock()
	}
	for _, record := range e.scanHistory {
		if next.matches(record.Path) {
			if record.Status == "reading" {
				record.Elapsed = max(0, nowMillis()-record.Started)
			}
			record.Status = "skipped"
		} else if record.Status == "skipped" {
			record.Status = "finished"
		}
	}
	changed := []string{}
	for _, p := range old.paths {
		if _, ok := slices.BinarySearch(next.paths, p); !ok {
			changed = append(changed, p)
		}
	}
	for _, p := range next.paths {
		if _, ok := slices.BinarySearch(old.paths, p); !ok {
			changed = append(changed, p)
		}
	}
	for _, r := range e.roots {
		key := skipPathKey(r.Path, runtime.GOOS)
		for _, p := range changed {
			if skipContains(key, p) || skipContains(p, key) {
				r.available = false
				if !r.paused {
					r.status = "building"
				}
				if r.scanning != nil && next.matches(r.scanning.Path) && r.readCancel != nil {
					r.readCancel()
					r.scanning = nil
					r.readCancel = nil
				}
				if next.matches(r.Path) {
					if !r.paused {
						r.status = "skipped"
					}
					r.count = 0
				}
				r.enqueue(watchNotice{Full: true, Reason: "configuration"})
				break
			}
		}
	}
	e.generation++
	e.signal()
	return nil
}

// Remove a skipped directory, including its own entry, from a generation built
// before the rule changed. The input stays immutable for current search readers.
func pruneSkipped(ctx context.Context, root string, t *tree, matcher *skipMatcher) (*tree, error) {
	if t == nil {
		return t, nil
	}
	drop := make([]bool, len(t.Nodes))
	removed := false
	for i, n := range t.Nodes {
		if err := cancelled(ctx, i); err != nil {
			return nil, err
		}
		if i == 0 {
			drop[0] = matcher.matches(root) || hiddenDirectory(root, true)
			continue
		}
		drop[i] = drop[n.Parent] || matcher.matches(t.path(root, uint32(i))) || hiddenDirectory(t.path(root, uint32(i)), n.Flags&flagDir != 0)
		removed = removed || drop[i]
	}
	if !removed {
		return t, nil
	}
	copyTree := *t
	copyTree.Nodes = make([]node, 0, len(t.Nodes))
	ids := make([]uint32, len(t.Nodes))
	for i, n := range t.Nodes {
		if err := cancelled(ctx, i); err != nil {
			return nil, err
		}
		if i > 0 && drop[i] {
			continue
		}
		ids[i] = uint32(len(copyTree.Nodes))
		n.Parent = ids[n.Parent]
		copyTree.Nodes = append(copyTree.Nodes, n)
	}
	if err := sortTree(ctx, &copyTree); err != nil {
		return nil, err
	}
	return &copyTree, nil
}
