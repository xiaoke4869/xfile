package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const CompareScanLimit = 10000
const CompareScanTimeout = 30 * time.Second
const CompareHashTimeout = 5 * time.Minute

type CompareConfig struct {
	Left      string `json:"left"`
	Right     string `json:"right"`
	Direction string `json:"direction"`
	Conflict  string `json:"conflict"`
}
type CompareSide struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Size       int64  `json:"size"`
	ModifiedNs string `json:"modifiedNs"`
}
type CompareRow struct {
	Relative string       `json:"relative"`
	Left     *CompareSide `json:"left"`
	Right    *CompareSide `json:"right"`
	Status   string       `json:"status"`
	Action   string       `json:"action"`
	Source   string       `json:"source"`
	Target   string       `json:"target"`
	Reason   string       `json:"reason"`
}
type CompareSummary struct {
	LeftFiles         int   `json:"leftFiles"`
	RightFiles        int   `json:"rightFiles"`
	LeftDirectories   int   `json:"leftDirectories"`
	RightDirectories  int   `json:"rightDirectories"`
	LeftOnly          int   `json:"leftOnly"`
	RightOnly         int   `json:"rightOnly"`
	Same              int   `json:"same"`
	Different         int   `json:"different"`
	Excluded          int   `json:"excluded"`
	CopyFiles         int   `json:"copyFiles"`
	CreateDirectories int   `json:"createDirectories"`
	Skipped           int   `json:"skipped"`
	CopyBytes         int64 `json:"copyBytes"`
}
type CompareAction struct {
	Kind   string `json:"kind"`
	Source string `json:"source"`
	Target string `json:"target"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type ComparePlan struct {
	ID       string          `json:"id"`
	Revision int64           `json:"revision"`
	Config   CompareConfig   `json:"config"`
	Rows     []CompareRow    `json:"rows"`
	Issues   []string        `json:"issues"`
	Summary  CompareSummary  `json:"summary"`
	Actions  []CompareAction `json:"actions"`
	nodes    map[string]*compareNode
}
type compareNode struct {
	side CompareSide
	info fs.FileInfo
	hash string
}
type CompareProgress struct {
	Revision   int64  `json:"revision"`
	Phase      string `json:"phase"`
	Entries    int    `json:"entries"`
	DoneBytes  int64  `json:"doneBytes"`
	TotalBytes int64  `json:"totalBytes"`
}

func compareCheckParents(path string) error {
	if err := CheckParents(path); err != nil {
		return err
	}
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && compareReparse(p, info) {
			return fmt.Errorf("操作路径含链接或重解析点：%s", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func compareRoot(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("请选择两个目录")
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		raw = filepath.Join(home, strings.TrimLeft(raw[1:], `/\`))
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	if err = compareCheckParents(abs); err != nil {
		return "", err
	}
	path, err := Canonical(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("请选择普通目录：%s", path)
	}
	return path, nil
}

// BuildComparePlan is read-only. Even excluded entries consume the shared budget.
func BuildComparePlan(ctx context.Context, c CompareConfig, notify ...func(CompareProgress)) (*ComparePlan, error) {
	if c.Direction != "left_to_right" && c.Direction != "right_to_left" {
		return nil, errors.New("请选择有效的合并方向")
	}
	if c.Conflict != "skip" && c.Conflict != "keep_both" {
		return nil, errors.New("请选择有效的同名处理方式")
	}
	var err error
	if c.Left, err = compareRoot(c.Left); err != nil {
		return nil, err
	}
	if c.Right, err = compareRoot(c.Right); err != nil {
		return nil, err
	}
	if PathsOverlap(c.Left, c.Right) {
		return nil, errors.New("对比目录不能相同或互为父子目录")
	}
	li, _ := os.Stat(c.Left)
	ri, _ := os.Stat(c.Right)
	if os.SameFile(li, ri) {
		return nil, errors.New("不能对比同一个目录")
	}
	p := &ComparePlan{Config: c, Rows: []CompareRow{}, Issues: []string{}, Actions: []CompareAction{}, nodes: map[string]*compareNode{}}
	progress := CompareProgress{Phase: "正在枚举目录"}
	last := time.Time{}
	emit := func(force bool) {
		if len(notify) > 0 && (force || time.Since(last) >= 100*time.Millisecond) {
			notify[0](progress)
			last = time.Now()
		}
	}
	scanCtx, cancel := context.WithTimeout(ctx, CompareScanTimeout)
	var walk func(string, map[string]*compareNode, string) error
	walk = func(root string, entries map[string]*compareNode, rel string) error {
		if err := CheckContext(scanCtx); err != nil {
			return err
		}
		path := filepath.Join(root, rel)
		if err := compareCheckParents(path); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		node := &compareNode{info: info, side: CompareSide{Path: path, Kind: "file", Size: info.Size(), ModifiedNs: strconv.FormatInt(info.ModTime().UnixNano(), 10)}}
		if compareReparse(path, info) || (!info.IsDir() && !info.Mode().IsRegular()) {
			node.side.Kind = "excluded"
		} else if info.IsDir() {
			node.side.Kind = "directory"
			node.side.Size = 0
		}
		p.nodes[path] = node
		if rel != "" {
			entries[rel] = node
		}
		if node.side.Kind != "directory" {
			return nil
		}
		dir, err := os.Open(path)
		if err != nil {
			return err
		}
		defer dir.Close()
		children := []fs.DirEntry{}
		for {
			if err = CheckContext(scanCtx); err != nil {
				return err
			}
			batch, readErr := dir.ReadDir(min(128, CompareScanLimit-progress.Entries+1))
			progress.Entries += len(batch)
			if progress.Entries > CompareScanLimit {
				return fmt.Errorf("双目录扫描超过 %d 项（包含目录及排除项），请选择更小的目录", CompareScanLimit)
			}
			children = append(children, batch...)
			emit(false)
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return readErr
			}
		}
		sort.Slice(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
		for _, child := range children {
			childRel := filepath.Join(rel, child.Name())
			// Links are recorded, never traversed or interpreted as missing entries.
			childPath := filepath.Join(root, childRel)
			childInfo, e := os.Lstat(childPath)
			if e != nil {
				return e
			}
			if compareReparse(childPath, childInfo) {
				n := &compareNode{info: childInfo, side: CompareSide{Path: childPath, Kind: "excluded", Size: childInfo.Size(), ModifiedNs: strconv.FormatInt(childInfo.ModTime().UnixNano(), 10)}}
				entries[childRel] = n
				p.nodes[childPath] = n
				continue
			}
			if err = walk(root, entries, childRel); err != nil {
				return err
			}
		}
		return CheckContext(scanCtx)
	}
	left, right := map[string]*compareNode{}, map[string]*compareNode{}
	err = walk(c.Left, left, "")
	if err == nil {
		err = walk(c.Right, right, "")
	}
	cancel()
	if err != nil {
		return nil, fmt.Errorf("无法完成目录枚举：%w", err)
	}
	source, dest := left, right
	targetRoot := c.Right
	if c.Direction == "right_to_left" {
		source, dest = right, left
		targetRoot = c.Left
	}
	relatives := map[string]bool{}
	for rel, n := range left {
		relatives[rel] = true
		if n.side.Kind == "file" {
			p.Summary.LeftFiles++
		} else if n.side.Kind == "directory" {
			p.Summary.LeftDirectories++
		}
	}
	for rel, n := range right {
		relatives[rel] = true
		if n.side.Kind == "file" {
			p.Summary.RightFiles++
		} else if n.side.Kind == "directory" {
			p.Summary.RightDirectories++
		}
	}
	keys := make([]string, 0, len(relatives))
	for rel := range relatives {
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	used := map[string]bool{}
	names := map[string]string{}
	conflicts := map[string]bool{}
	nameKey := func(rel string) string {
		path := filepath.Join(targetRoot, rel)
		return ProbeNameKey(filepath.Dir(path))(path)
	}
	for _, rel := range keys {
		key := nameKey(rel)
		used[key] = true
		if previous, ok := names[key]; ok && previous != rel {
			conflicts[rel] = true
			conflicts[previous] = true
		} else {
			names[key] = rel
		}
	}
	needHash := map[string]*compareNode{}
	for _, rel := range keys {
		a, b := left[rel], right[rel]
		if a != nil && b != nil && a.side.Kind == "file" && b.side.Kind == "file" && a.side.Size == b.side.Size {
			needHash[a.side.Path] = a
			needHash[b.side.Path] = b
		}
		n := source[rel]
		d := dest[rel]
		if n != nil && n.side.Kind == "file" && (d == nil || c.Conflict == "keep_both" && d.side.Kind == "file") {
			needHash[n.side.Path] = n
		}
	}
	for _, n := range needHash {
		progress.TotalBytes += n.side.Size
	}
	hashCtx, hashCancel := context.WithTimeout(ctx, CompareHashTimeout)
	defer hashCancel()
	progress.Phase = "正在校验文件内容"
	emit(true)
	hashPaths := make([]string, 0, len(needHash))
	for path := range needHash {
		hashPaths = append(hashPaths, path)
	}
	sort.Strings(hashPaths)
	for _, path := range hashPaths {
		n := needHash[path]
		before := progress.DoneBytes
		if n.hash, err = HashFile(hashCtx, path, func(read int64) { progress.DoneBytes = before + read; emit(false) }); err != nil {
			return nil, fmt.Errorf("无法校验 %s：%w", path, err)
		}
		if err = compareNodeIntact(n, true); err != nil {
			return nil, err
		}
		progress.DoneBytes = before + n.side.Size
		emit(false)
	}
	for _, rel := range keys {
		if err = CheckContext(ctx); err != nil {
			return nil, err
		}
		a, b := left[rel], right[rel]
		n, d := source[rel], dest[rel]
		row := CompareRow{Relative: filepath.ToSlash(rel), Action: "none"}
		if a != nil {
			side := a.side
			row.Left = &side
		}
		if b != nil {
			side := b.side
			row.Right = &side
		}
		if n != nil {
			row.Source = n.side.Path
			row.Target = filepath.Join(targetRoot, rel)
		}
		switch {
		case conflicts[rel]:
			row.Status = "name_conflict"
			row.Action = "block"
			row.Reason = "名称在目标卷上冲突"
		case a != nil && a.side.Kind == "excluded" || b != nil && b.side.Kind == "excluded":
			row.Status = "excluded"
			row.Reason = "不跟随链接或复制特殊文件"
			p.Summary.Excluded++
			if n != nil && n.side.Kind != "excluded" && d != nil {
				row.Action = "block"
				row.Reason = "目标被链接或特殊文件占用"
			}
		case a != nil && b != nil && a.side.Kind != b.side.Kind:
			row.Status = "type_conflict"
			row.Action = "block"
			row.Reason = "文件与目录互相占位"
		case a == nil:
			row.Status = "right_only"
			if b.side.Kind == "file" {
				p.Summary.RightOnly++
			}
		case b == nil:
			row.Status = "left_only"
			if a.side.Kind == "file" {
				p.Summary.LeftOnly++
			}
		case a.side.Kind == "directory":
			row.Status = "both_directories"
		case a.side.Size == b.side.Size && a.hash == b.hash:
			row.Status = "same"
			p.Summary.Same++
		default:
			row.Status = "different"
			p.Summary.Different++
		}
		if row.Action != "block" && n != nil && n.side.Kind != "excluded" && row.Status != "excluded" {
			if d == nil {
				if n.side.Kind == "directory" {
					row.Action = "mkdir"
				} else {
					row.Action = "copy"
				}
			}
			if row.Status == "different" {
				row.Action = "skip"
				row.Reason = "保留目标原文件"
				p.Summary.Skipped++
				if c.Conflict == "keep_both" {
					ext := filepath.Ext(rel)
					stem := strings.TrimSuffix(rel, ext)
					for suffix := 2; ; suffix++ {
						candidate := fmt.Sprintf("%s__%d%s", stem, suffix, ext)
						if !used[nameKey(candidate)] {
							used[nameKey(candidate)] = true
							row.Target = filepath.Join(targetRoot, candidate)
							break
						}
					}
					row.Action = "copy"
					row.Reason = "保留两份，来源副本追加编号"
					p.Summary.Skipped--
				}
			}
		}
		if row.Action == "copy" || row.Action == "mkdir" {
			if err = ValidName(filepath.Base(row.Target)); err != nil {
				row.Action = "block"
				row.Reason = err.Error()
			} else {
				action := CompareAction{Kind: row.Action, Source: row.Source, Target: row.Target}
				if row.Action == "copy" {
					action.Size = n.side.Size
					action.SHA256 = n.hash
					p.Summary.CopyFiles++
					p.Summary.CopyBytes += n.side.Size
				} else {
					p.Summary.CreateDirectories++
				}
				p.Actions = append(p.Actions, action)
			}
		}
		if row.Action == "block" {
			p.Issues = append(p.Issues, row.Relative+"："+row.Reason)
		}
		p.Rows = append(p.Rows, row)
	}
	sort.SliceStable(p.Actions, func(i, j int) bool {
		a, b := p.Actions[i], p.Actions[j]
		if a.Kind != b.Kind {
			return a.Kind == "mkdir"
		}
		if a.Kind == "mkdir" {
			da, db := strings.Count(a.Target, string(filepath.Separator)), strings.Count(b.Target, string(filepath.Separator))
			if da != db {
				return da < db
			}
		}
		return a.Target < b.Target
	})
	// Bind metadata, content evidence and exact destinations in a deterministic digest.
	fingerprint := sha256.New()
	enc := json.NewEncoder(fingerprint)
	_ = enc.Encode(c)
	paths := make([]string, 0, len(p.nodes))
	for path := range p.nodes {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		n := p.nodes[path]
		_ = enc.Encode(struct {
			Side CompareSide
			Mode uint32
			Hash string
		}{n.side, uint32(n.info.Mode()), n.hash})
	}
	_ = enc.Encode(p.Actions)
	p.ID = hex.EncodeToString(fingerprint.Sum(nil))
	emit(true)
	return p, nil
}

func compareNodeIntact(n *compareNode, metadata bool) error {
	if err := compareCheckParents(n.side.Path); err != nil {
		return err
	}
	now, err := os.Lstat(n.side.Path)
	if err != nil {
		return err
	}
	if !os.SameFile(n.info, now) || n.info.Mode() != now.Mode() {
		return fmt.Errorf("路径已被替换：%s", n.side.Path)
	}
	if metadata && !now.IsDir() && (n.info.Size() != now.Size() || !n.info.ModTime().Equal(now.ModTime())) {
		return fmt.Errorf("文件已变化：%s", n.side.Path)
	}
	return nil
}

func ValidateComparePlan(ctx context.Context, p *ComparePlan) error {
	fresh, err := BuildComparePlan(ctx, p.Config)
	if err != nil {
		return err
	}
	if fresh.ID != p.ID {
		return errors.New("来源或目标已变化，请刷新对比并重新确认")
	}
	for path, n := range p.nodes {
		other := fresh.nodes[path]
		if other == nil || !os.SameFile(n.info, other.info) {
			return fmt.Errorf("路径已被替换：%s", path)
		}
	}
	return nil
}
