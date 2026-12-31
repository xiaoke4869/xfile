// Package search maintains a disposable file-name index. It never reads file contents.
package search

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	PageSize        = 1000
	maxNodes        = 10_000_000
	maxRoots        = 32
	maxSessionBytes = 16 << 20 // Two sessions together are limited to 32 MiB of result IDs.
)
const (
	flagDir uint8 = 1 << iota
	flagLink
	flagHidden
	flagBlocked
)

var (
	ErrExpired   = errors.New("搜索会话不可用")
	ErrCancelled = errors.New("搜索已取消")
)

type Root struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Fast bool   `json:"fast"`
}
type RootState struct {
	Root
	Volume     string        `json:"volume"`
	Mode       string        `json:"mode"`
	Status     string        `json:"status"`
	Count      int           `json:"count"`
	Issues     []Issue       `json:"issues"`
	IssueCount int           `json:"issueCount"`
	Updated    int64         `json:"updated"`
	Error      string        `json:"error"`
	Scanning   *ScanProgress `json:"scanning"`
}
type ScanProgress struct {
	Path        string `json:"path"`
	Started     int64  `json:"started"`
	Elapsed     int64  `json:"elapsed"`
	Directories int    `json:"directories"`
	Files       int    `json:"files"`
}
type ScanRecord struct {
	ScanProgress
	ID      string `json:"id"`
	RootID  string `json:"rootID"`
	Status  string `json:"status"`
	BatchID string `json:"batchID"`
	timings *scanTimings
}
type DirectoryTiming struct {
	RootID  string `json:"rootID"`
	BatchID string `json:"batchID"`
	Path    string `json:"path"`
	Elapsed int64  `json:"elapsed"`
}
type SkipRule struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
	Preset  bool   `json:"preset"`
}
type SkipConfiguration struct {
	Paths     []string        `json:"paths"`
	Overrides map[string]bool `json:"overrides"`
}
type Issue struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}
type State struct {
	Stopped           bool              `json:"stopped"`
	ControlError      string            `json:"controlError"`
	ScanHistory       []ScanRecord      `json:"scanHistory"`
	ScanTimings       []DirectoryTiming `json:"scanTimings"`
	ConfigError       string            `json:"configError"`
	IndexError        string            `json:"indexError"`
	Roots             []RootState       `json:"roots"`
	Generation        string            `json:"generation"`
	Suggestions       []Root            `json:"suggestions"`
	FastAvailable     bool              `json:"fastAvailable"`
	SkipRules         []SkipRule        `json:"skipRules"`
	SkipConfiguration SkipConfiguration `json:"skipConfiguration"`
	SkipConfigError   string            `json:"skipConfigError"`
}
type Query struct {
	Text       string `json:"text"`
	Kind       string `json:"kind"`
	Extensions string `json:"extensions"`
	RootID     string `json:"rootID"`
	Directory  string `json:"directory"`
	Hidden     bool   `json:"hidden"`
}
type Hit struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	RootID        string `json:"rootID"`
	ObjectID      string `json:"objectID"`
	Volume        string `json:"-"`
	Size          *int64 `json:"size"`
	Modified      int64  `json:"modified"`
	MetadataError string `json:"metadataError,omitempty"`
}
type Page struct {
	Session    string `json:"session"`
	Generation string `json:"generation"`
	Items      []Hit  `json:"items"`
	Cursor     string `json:"cursor"`
	Total      int    `json:"total"`
	Complete   bool   `json:"complete"`
	Pending    bool   `json:"pending"`
	Partial    bool   `json:"partial"`
	Error      string `json:"error"`
}

// Parents precede children. Root is node 0; every directory entry has its own
// slot, even when several entries refer to the same underlying hard-linked file.
type node struct {
	Name   string
	Fold   string
	Object uint64
	Mask   uint64
	Parent uint32
	Flags  uint8
}
type tree struct {
	Nodes      []node
	Order      []uint32
	Volume     string
	Journal    uint64
	Checkpoint uint64
	WatchID    string
}

// sizeScanKey enables the additional bulk attributes only for size scans.
type sizeScanKey struct{}

// Reuse native enumeration buffers across the bounded directory workers.
var directoryBufferPool = sync.Pool{New: func() any { return new([64 << 10]byte) }}

type dirItem struct {
	Size, Modified int64
	Regular        bool
	Name           string
	Object         uint64
	Flags          uint8
}

type watchState struct {
	Stopped        <-chan struct{}
	Mode, Identity string
	Checkpoint     uint64
	Resumed        bool
}

type nativeScanner struct {
	Scan  func(context.Context, *tree, []string, []string, func(int)) (scanResult, error)
	Close func()
}

func folded(s string) string { return cases.Fold().String(norm.NFC.String(s)) }

// A small byte-presence filter rejects impossible matches without reading the
// full name. Collisions are harmless; every survivor still gets an exact match.
func nameMask(s string) uint64 {
	var mask uint64
	for i := 0; i < len(s); i++ {
		mask |= uint64(1) << (s[i] & 63)
	}
	return mask
}
func kind(n node) string {
	if n.Flags&flagLink != 0 {
		return "link"
	}
	if n.Flags&flagDir != 0 {
		return "directory"
	}
	return "file"
}
func (t *tree) path(root string, id uint32) string {
	if id == 0 {
		return root
	}
	parts := make([]string, 0, 12)
	for id != 0 && int(id) < len(t.Nodes) {
		n := t.Nodes[id]
		parts = append(parts, n.Name)
		id = n.Parent
	}
	for a, b := 0, len(parts)-1; a < b; a, b = a+1, b-1 {
		parts[a], parts[b] = parts[b], parts[a]
	}
	return filepath.Join(append([]string{root}, parts...)...)
}
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func cancelled(ctx context.Context, i int) error {
	if i&1023 == 0 {
		return ctx.Err()
	}
	return nil
}
func nowMillis() int64 { return time.Now().UnixMilli() }
