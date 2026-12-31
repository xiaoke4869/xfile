package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"xfile/internal/core"
	"xfile/internal/search"
)

type SearchLocation struct {
	Directory string `json:"directory"`
	Select    string `json:"select"`
}

func (s *FileService) search() (*search.Engine, error) {
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	if s.searchEngine != nil {
		return s.searchEngine, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	// Keep existing root/skip configuration, but store derived indexes locally.
	indexDir := filepath.Join(config, "xfile", "search")
	if runtime.GOOS == "windows" {
		indexDir = filepath.Join(cache, "xfile", "search")
	}
	s.searchEngine, err = search.NewWithIndexPath(filepath.Join(cache, "xfile", "search"), filepath.Join(config, "xfile", "search-roots.json"), filepath.Join(indexDir, "index.db"), func() {
		if s.app != nil {
			s.app.Event.Emit("xfile:search-state")
		}
	})
	return s.searchEngine, err
}
func (s *FileService) searchOwner(ctx context.Context) (string, error) {
	return s.registeredSearchWindow(ctx, "feature-search")
}
func (s *FileService) registeredSearchWindow(ctx context.Context, name string) (string, error) {
	w := callerWindow(ctx)
	if w == nil || w.Name() != name {
		return "", errors.New("请在全局搜索窗口中操作")
	}
	s.mu.Lock()
	id, ok := s.windowIDs[w.Name()]
	s.mu.Unlock()
	if !ok || id != w.ID() {
		return "", errors.New("搜索窗口已关闭，请重新打开")
	}
	return w.Name() + ":" + strconv.FormatUint(uint64(w.ID()), 10), nil
}
func (s *FileService) SearchIndexState(ctx context.Context) (search.State, error) {
	if _, err := s.searchOwner(ctx); err != nil {
		return search.State{}, err
	}
	e, err := s.search()
	if err != nil {
		return search.State{}, err
	}
	state := e.State()
	state.Suggestions = search.Suggestions()
	return state, nil
}

// SearchIndexTask exposes only activity to the registered main window. In
// particular it must not call search(), which would initialize the index.
func (s *FileService) SearchIndexTask(ctx context.Context) (search.TaskState, error) {
	w := callerWindow(ctx)
	if w == nil || w.Name() != "main" {
		return search.TaskState{}, errors.New("请在主窗口中查看索引任务")
	}
	s.mu.Lock()
	id, registered := s.windowIDs[w.Name()]
	s.mu.Unlock()
	if !registered || id != w.ID() {
		return search.TaskState{}, errors.New("主窗口已关闭，请重新打开")
	}
	s.searchMu.Lock()
	e := s.searchEngine
	s.searchMu.Unlock()
	if e == nil {
		return search.TaskState{Roots: []search.TaskRoot{}, History: []search.ScanBatch{}, Files: []search.IndexedFile{}}, nil
	}
	return e.TaskState(), nil
}

func (s *FileService) StopSearchIndex(ctx context.Context, rootID string) error {
	return s.controlSearchIndex(ctx, rootID, false)
}

func (s *FileService) ContinueSearchIndex(ctx context.Context, rootID string) error {
	return s.controlSearchIndex(ctx, rootID, true)
}

func (s *FileService) controlSearchIndex(ctx context.Context, rootID string, running bool) error {
	w := callerWindow(ctx)
	if w == nil || w.Name() != "main" && w.Name() != "feature-search" {
		return errors.New("请在主窗口或全局搜索窗口中操作索引")
	}
	s.mu.Lock()
	id, registered := s.windowIDs[w.Name()]
	s.mu.Unlock()
	if !registered || id != w.ID() {
		return errors.New("窗口已关闭，请重新打开")
	}
	if w.Name() == "main" && rootID != "" {
		return errors.New("请在全局搜索窗口中操作单个索引范围")
	}
	// Controlling an absent task must not initialize the search engine.
	s.searchMu.Lock()
	e := s.searchEngine
	s.searchMu.Unlock()
	if e == nil {
		return nil
	}
	if running {
		return e.ContinueScanning(rootID)
	}
	return e.StopScanning(rootID)
}
func (s *FileService) SaveSearchRoots(ctx context.Context, roots []search.Root) error {
	if _, err := s.searchOwner(ctx); err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	return e.Configure(roots)
}
func (s *FileService) SkipSearchDirectory(ctx context.Context, path string) error {
	if _, err := s.searchOwner(ctx); err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	return e.SkipDirectory(path)
}
func (s *FileService) SaveSearchSkips(ctx context.Context, config search.SkipConfiguration) error {
	if _, err := s.searchOwner(ctx); err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	return e.SaveSkips(config)
}
func (s *FileService) ChooseSearchDirectory(ctx context.Context) (string, error) {
	if _, err := s.searchOwner(ctx); err != nil {
		return "", err
	}
	return s.chooseDirectory(callerWindow(ctx))
}
func (s *FileService) StartSearch(ctx context.Context, request string, q search.Query) (string, error) {
	owner, err := s.searchOwner(ctx)
	if err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(request, 10, 53)
	if err != nil {
		return "", errors.New("搜索请求号无效")
	}
	e, err := s.search()
	if err != nil {
		return "", err
	}
	return e.Start(owner, n, q)
}
func (s *FileService) SearchPage(ctx context.Context, session, cursor string, limit int) (search.Page, error) {
	owner, err := s.searchOwner(ctx)
	if err != nil {
		return search.Page{}, err
	}
	e, err := s.search()
	if err != nil {
		return search.Page{}, err
	}
	page, err := e.Page(owner, session, cursor, limit)
	if err != nil {
		return page, err
	}
	// Enrich only this batch, outside the index lock. Names remain index-only.
	for i := range page.Items {
		if err := ctx.Err(); err != nil {
			return search.Page{}, err
		}
		hit := &page.Items[i]
		info, statErr := os.Lstat(hit.Path)
		if statErr != nil {
			hit.MetadataError = statErr.Error()
			continue
		}
		hit.Modified = info.ModTime().UnixMilli()
		if hit.Kind != "directory" {
			size := info.Size()
			hit.Size = &size
		}
	}
	return page, nil
}
func (s *FileService) CancelSearch(ctx context.Context, request string) error {
	owner, err := s.searchOwner(ctx)
	if err != nil {
		return err
	}
	n, err := strconv.ParseUint(request, 10, 53)
	if err != nil {
		return errors.New("搜索请求号无效")
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	e.Cancel(owner, n)
	return nil
}
func (s *FileService) RebuildSearchIndex(ctx context.Context, rootID string) error {
	if _, err := s.searchOwner(ctx); err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	return e.Rebuild(rootID)
}
func (s *FileService) RefreshSearchIndex(ctx context.Context) error {
	if _, err := s.searchOwner(ctx); err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	e.Refresh()
	return nil
}
func (s *FileService) closeSearchOwner(owner string) {
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	if s.searchEngine != nil {
		s.searchEngine.CloseOwner(owner)
	}
}
func (s *FileService) ServiceShutdown() error {
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	if s.searchEngine != nil {
		s.searchEngine.Close()
		s.searchEngine.Wait()
	}
	return nil
}

// SearchResultAction returns a verified path for copying, or opens/navigates via
// ordinary-privilege application methods. It never accepts a client-provided path.
func (s *FileService) SearchResultAction(ctx context.Context, id, action string) (string, error) {
	owner, err := s.resultOwner(ctx)
	if err != nil {
		return "", err
	}
	e, err := s.search()
	if err != nil {
		return "", err
	}
	hit, err := resolveResult(e, owner, id)
	if err != nil {
		return "", err
	}
	if action != "copy" && action != "open" && action != "locate" {
		return "", errors.New("搜索操作无效")
	}
	if err = search.VerifyHit(hit); err != nil {
		e.Hint()
		return "", err
	}
	if action == "copy" {
		return hit.Path, nil
	}
	if hit.Kind == "link" {
		return "", errors.New("链接仅支持复制路径")
	}
	if action == "open" && hit.Kind == "file" {
		return "", s.OpenFile(hit.Path)
	}
	location := &SearchLocation{Directory: filepath.Dir(hit.Path), Select: hit.Path}
	if action == "open" && hit.Kind == "directory" {
		location.Directory = hit.Path
		location.Select = ""
	}
	s.mu.Lock()
	s.searchLocation = location
	s.mu.Unlock()
	s.ShowMainWindow()
	if s.app != nil {
		s.app.Event.Emit("xfile:search-locate")
	}
	return "", nil
}
func (s *FileService) takeSearchLocation() *SearchLocation {
	s.mu.Lock()
	defer s.mu.Unlock()
	location := s.searchLocation
	s.searchLocation = nil
	return location
}
func (s *FileService) TakeSearchLocation(ctx context.Context) (*SearchLocation, error) {
	w := callerWindow(ctx)
	if w == nil || w.Name() != "main" {
		return nil, errors.New("请在文件浏览窗口中定位")
	}
	return s.takeSearchLocation(), nil
}

// Expanded rows are bound to a verified search ancestor. Never follow links
// between that ancestor and the requested child.
type SearchSelection struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

func (s *FileService) SearchResultPaths(ctx context.Context, selections []SearchSelection) ([]string, error) {
	owner, err := s.resultOwner(ctx)
	if err != nil {
		return nil, err
	}
	e, err := s.search()
	if err != nil {
		return nil, err
	}
	if len(selections) == 0 {
		return nil, errors.New("请先选择项目")
	}
	paths := make([]string, 0, len(selections))
	for _, selection := range selections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hit, err := resolveResult(e, owner, selection.ID)
		if err != nil {
			return nil, err
		}
		if err = search.VerifyHit(hit); err != nil {
			e.Hint()
			return nil, err
		}
		target := filepath.Clean(selection.Path)
		relative, err := filepath.Rel(hit.Path, target)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			return nil, errors.New("项目不属于此搜索结果")
		}
		if relative != "." {
			if hit.Kind != "directory" {
				return nil, errors.New("搜索结果不是目录")
			}
			current := hit.Path
			for _, part := range strings.Split(relative, string(filepath.Separator)) {
				current = filepath.Join(current, part)
				info, err := os.Lstat(current)
				if err != nil {
					return nil, err
				}
				if info.Mode()&os.ModeSymlink != 0 {
					return nil, errors.New("不能操作链接")
				}
				canonical, err := core.Canonical(current)
				if err != nil {
					return nil, err
				}
				if canonical != current {
					return nil, errors.New("目录路径已变化，无法操作此项目")
				}
			}
		}
		paths = append(paths, target)
	}
	return paths, nil
}
func (s *FileService) SearchEntryLocation(ctx context.Context, selection SearchSelection, enter bool) error {
	paths, err := s.SearchResultPaths(ctx, []SearchSelection{selection})
	if err != nil {
		return err
	}
	target := paths[0]
	location := &SearchLocation{Directory: filepath.Dir(target), Select: target}
	if enter {
		info, err := os.Lstat(target)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("请选择目录")
		}
		location.Directory = target
		location.Select = ""
	}
	s.mu.Lock()
	s.searchLocation = location
	s.mu.Unlock()
	s.ShowMainWindow()
	if s.app != nil {
		s.app.Event.Emit("xfile:search-locate")
	}
	return nil
}
