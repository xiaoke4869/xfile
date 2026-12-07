package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"xfile/internal/core"
)

type SidebarFavorite struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
}

type SidebarState struct {
	Version   int               `json:"version"`
	Width     int               `json:"width"`
	Hidden    bool              `json:"hidden"`
	Favorites []SidebarFavorite `json:"favorites"`
}

func normalizeSidebar(state SidebarState) (SidebarState, error) {
	if state.Version != 1 {
		return state, errors.New("侧边栏配置版本不支持，已保留原文件")
	}
	state.Width = max(180, min(360, state.Width))
	favorites := make([]SidebarFavorite, 0, len(state.Favorites))
	seen := make(map[string]bool)
	for _, favorite := range state.Favorites {
		if !filepath.IsAbs(favorite.Path) || strings.ContainsRune(favorite.Path, 0) {
			return state, errors.New("侧边栏配置包含无效路径，已保留原文件")
		}
		favorite.Path = filepath.Clean(favorite.Path)
		key := favorite.Path
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if !seen[key] {
			seen[key] = true
			favorites = append(favorites, favorite)
		}
	}
	state.Favorites = favorites
	return state, nil
}

// Missing targets stay in the configuration so users can reconnect drives or unpin them.
func (s *FileService) loadSidebar() (*SidebarState, error) {
	if s.sidebarPath == "" {
		return nil, errors.New("无法确定侧边栏配置目录")
	}
	if err := core.CheckParents(s.sidebarPath); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.sidebarPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state SidebarState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("侧边栏配置损坏，已保留原文件：%w", err)
	}
	state, err = normalizeSidebar(state)
	return &state, err
}

func (s *FileService) LoadSidebar() (*SidebarState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadSidebar()
}

func (s *FileService) SaveSidebar(state SidebarState) (SidebarState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Do not replace unreadable, corrupt or newer configurations with defaults.
	if _, err := s.loadSidebar(); err != nil {
		return SidebarState{}, err
	}
	state, err := normalizeSidebar(state)
	if err != nil {
		return SidebarState{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.sidebarPath), 0700); err != nil {
		return SidebarState{}, err
	}
	if err := core.AtomicJSON(s.sidebarPath, state); err != nil {
		return SidebarState{}, err
	}
	return state, nil
}

type FavoriteEntriesResult struct {
	Entries []core.Entry    `json:"entries"`
	Issues  []FavoriteIssue `json:"issues"`
}

type FavoriteIssue struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Inspect paths before adding or opening shortcuts; never modify the source files.
func (s *FileService) FavoriteEntries(paths []string) FavoriteEntriesResult {
	result := FavoriteEntriesResult{Entries: []core.Entry{}, Issues: []FavoriteIssue{}}
	for _, path := range paths {
		entry, err := favoriteEntry(path)
		if err != nil {
			result.Issues = append(result.Issues, FavoriteIssue{Path: path, Error: err.Error()})
		} else {
			result.Entries = append(result.Entries, entry)
		}
	}
	return result
}

func favoriteEntry(path string) (core.Entry, error) {
	if !filepath.IsAbs(path) {
		return core.Entry{}, errors.New("请选择有效的本地路径")
	}
	info, err := os.Lstat(filepath.Clean(path))
	if err != nil {
		return core.Entry{}, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return core.Entry{}, errors.New("只支持普通文件和文件夹，不支持链接或特殊文件")
	}
	target, err := core.Canonical(path)
	if err != nil {
		return core.Entry{}, err
	}
	return core.Entry{Path: target, Name: filepath.Base(target), Dir: info.IsDir(), Size: info.Size(), Modified: info.ModTime().UnixMilli()}, nil
}
