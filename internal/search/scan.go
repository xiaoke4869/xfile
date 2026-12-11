package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

func validEntryName(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.ValidString(name) && !strings.ContainsAny(name, "/\x00") && filepath.Base(name) == name
}

// Dot directories are a code-level exclusion, independent of saved rules.
// A dot file itself remains controlled by the query's hidden-items switch.
func hiddenDirectory(path string, directory bool) bool {
	if !directory {
		path = filepath.Dir(path)
	}
	for {
		if strings.HasPrefix(filepath.Base(path), ".") && filepath.Base(path) != "." {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

type scanResult struct {
	Tree       *tree
	Issues     []Issue
	IssueCount int
	Unchanged  bool
}

// scan builds off to the side. Readers retain the previous immutable generation.
// A failed directory keeps its old subtree, rather than interpreting denial as deletion.
func scan(ctx context.Context, root string, old *tree, dirty []string, excluded string, progress func(int)) (scanResult, error) {
	control, _ := ctx.Value(scanControlKey{}).(*scanControl)
	skipped := func(p string) bool {
		return hiddenDirectory(p, false) || excluded != "" && within(excluded, p) || control != nil && control.skip != nil && control.skip(p)
	}
	volume, err := volumeID(root)
	if err != nil {
		return scanResult{}, err
	}
	t := &tree{Volume: volume, Nodes: make([]node, 1, 4096)}
	t.Nodes[0] = node{Name: filepath.Base(root), Fold: folded(filepath.Base(root)), Flags: flagDir}
	if info, e := os.Lstat(root); e == nil {
		t.Nodes[0].Object, _ = pathObjectID(root, info)
	}
	result := scanResult{Tree: t}
	oldDirs := map[string]uint32{}
	var firstChild, nextSibling []uint32
	if old != nil && old.Volume == volume {
		firstChild = make([]uint32, len(old.Nodes))
		nextSibling = make([]uint32, len(old.Nodes))
		for i, n := range old.Nodes {
			if err := cancelled(ctx, i); err != nil {
				return result, err
			}
			if i > 0 {
				nextSibling[i] = firstChild[n.Parent]
				firstChild[n.Parent] = uint32(i)
			}
			if n.Flags&flagDir != 0 && n.Flags&flagLink == 0 {
				oldDirs[old.path(root, uint32(i))] = uint32(i)
			}
		}
	}
	issuePaths := map[string]bool{}
	issue := func(path string, err error) {
		if issuePaths[path] {
			return
		}
		issuePaths[path] = true
		result.IssueCount++
		if len(result.Issues) < 50 {
			result.Issues = append(result.Issues, Issue{path, err.Error()})
		}
	}
	copySubtree := func(oldID, parent uint32) error {
		t.Nodes[parent].Flags |= old.Nodes[oldID].Flags & flagBlocked
		type pair struct{ old, new uint32 }
		pending := []pair{{oldID, parent}}
		for len(pending) > 0 {
			p := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			for child := firstChild[p.old]; child != 0; child = nextSibling[child] {
				if err := cancelled(ctx, len(t.Nodes)); err != nil {
					return err
				}
				if len(t.Nodes) >= maxNodes {
					return errors.New("索引超过一千万条，请缩小索引范围")
				}
				n := old.Nodes[child]
				if skipped(old.path(root, child)) || hiddenDirectory(old.path(root, child), n.Flags&flagDir != 0) {
					continue
				}
				n.Parent = p.new
				id := uint32(len(t.Nodes))
				t.Nodes = append(t.Nodes, n)
				if firstChild[child] != 0 {
					pending = append(pending, pair{child, id})
				}
			}
		}
		return nil
	}
	type work struct {
		path   string
		parent uint32
	}
	queue := []work{{root, 0}}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		w := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if len(t.Nodes) >= maxNodes {
			return result, errors.New("索引超过一千万条，请缩小索引范围")
		}
		if skipped(w.path) || hiddenDirectory(w.path, true) {
			continue
		}
		// Walk cached immediate listings to recover the durable frontier. Copying
		// an entire subtree here would conceal pending or failed grandchildren.
		if oldID, ok := oldDirs[w.path]; ok && control != nil && control.store != nil && control.complete[w.path] && t.Nodes[w.parent].Object == old.Nodes[oldID].Object {
			for child := firstChild[oldID]; child != 0; child = nextSibling[child] {
				if err := cancelled(ctx, len(t.Nodes)); err != nil {
					return result, err
				}
				n := old.Nodes[child]
				p := filepath.Join(w.path, n.Name)
				if skipped(p) || hiddenDirectory(p, n.Flags&flagDir != 0) {
					continue
				}
				if len(t.Nodes) >= maxNodes {
					return result, errors.New("索引超过一千万条，请缩小索引范围")
				}
				n.Parent = w.parent
				id := uint32(len(t.Nodes))
				t.Nodes = append(t.Nodes, n)
				if n.Flags&flagDir != 0 && n.Flags&flagLink == 0 {
					queue = append(queue, work{p, id})
				}
			}
			continue
		}
		if w.path != root {
			v, e := volumeID(w.path)
			if e == nil && v != volume {
				e = errors.New("挂载卷未加入索引范围")
			}
			if e != nil {
				issue(w.path, e)
				t.Nodes[w.parent].Flags |= flagBlocked
				if control != nil && control.store != nil {
					if err := control.store.failDirectory(ctx, control.rootID, w.path, e); err != nil {
						return result, err
					}
				}
				if oldID, ok := oldDirs[w.path]; ok {
					if err := copySubtree(oldID, w.parent); err != nil {
						return result, err
					}
				}
				continue
			}
		}
		if oldID, ok := oldDirs[w.path]; ok && len(dirty) > 0 && (control == nil || control.store == nil) {
			affected := t.Nodes[w.parent].Object != old.Nodes[oldID].Object
			for _, p := range dirty {
				if within(w.path, p) || within(p, w.path) {
					affected = true
					break
				}
			}
			if !affected {
				if err := copySubtree(oldID, w.parent); err != nil {
					return result, err
				}
				continue
			}
		}
		start := len(t.Nodes)
		var oldFiles map[string]node
		if control != nil && control.changedFiles != nil {
			oldFiles = map[string]node{}
			if oldID, ok := oldDirs[w.path]; ok {
				for child := firstChild[oldID]; child != 0; child = nextSibling[child] {
					n := old.Nodes[child]
					oldFiles[n.Name] = n
				}
			}
		}
		var indexedFiles []string
		children := []work{}
		readCtx := ctx
		report := func(int, int) {}
		finish := func() {}
		if control != nil && control.begin != nil {
			readCtx, report, finish = control.begin(w.path)
		}
		var writer *directoryWriter
		if control != nil && control.store != nil {
			writer, err = control.store.beginDirectory(ctx, control.rootID, w.path)
			if err != nil {
				finish()
				return result, fmt.Errorf("保存扫描进度失败：%w", err)
			}
		}
		var saveErr error
		directories, files := 0, 0
		visit := func(item dirItem) error {
			if err := readCtx.Err(); err != nil {
				return err
			}
			if item.Flags&flagDir != 0 {
				directories++
			} else {
				files++
			}
			report(directories, files)
			if !validEntryName(item.Name) {
				return fmt.Errorf("目录项名称无效")
			}
			if skipped(filepath.Join(w.path, item.Name)) || item.Flags&flagDir != 0 && strings.HasPrefix(item.Name, ".") {
				return nil
			}
			if len(t.Nodes) >= maxNodes {
				return errors.New("索引超过一千万条，请缩小索引范围")
			}
			if writer != nil {
				if saveErr = writer.add(readCtx, item); saveErr != nil {
					return saveErr
				}
			}
			n := node{Name: item.Name, Fold: folded(item.Name), Object: item.Object, Parent: w.parent, Flags: item.Flags}
			if strings.HasPrefix(item.Name, ".") || t.Nodes[w.parent].Flags&flagHidden != 0 {
				n.Flags |= flagHidden
			}
			id := uint32(len(t.Nodes))
			t.Nodes = append(t.Nodes, n)
			if oldFiles != nil && n.Flags&(flagDir|flagLink) == 0 {
				previous, exists := oldFiles[n.Name]
				path := filepath.Join(w.path, n.Name)
				if !exists || previous.Object != n.Object || previous.Flags&(flagDir|flagLink) != 0 || control.changedFiles[path] {
					indexedFiles = append(indexedFiles, path)
					if len(indexedFiles) > maxIndexedFiles {
						indexedFiles = indexedFiles[1:]
					}
				}
			}
			if n.Flags&flagDir != 0 && n.Flags&flagLink == 0 {
				children = append(children, work{filepath.Join(w.path, item.Name), id})
			}
			return nil
		}
		err := readCtx.Err()
		if err == nil {
			err = readDirectory(readCtx, w.path, visit)
		}
		finish()
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if skipped(w.path) {
			t.Nodes = t.Nodes[:start]
			continue
		}
		if saveErr != nil {
			return result, fmt.Errorf("保存索引失败：%w", saveErr)
		}
		if err != nil {
			if writer != nil {
				if saveErr = writer.store.failDirectory(ctx, writer.root, writer.path, err); saveErr != nil {
					return result, fmt.Errorf("保存扫描失败状态失败：%w", saveErr)
				}
			}
			t.Nodes = t.Nodes[:start]
			if w.path == root {
				return result, err
			}
			issue(w.path, err)
			t.Nodes[w.parent].Flags |= flagBlocked
			if oldID, ok := oldDirs[w.path]; ok {
				if err := copySubtree(oldID, w.parent); err != nil {
					return result, err
				}
			}
		} else {
			if writer != nil {
				if err = writer.commit(ctx, directories, files); err != nil {
					return result, fmt.Errorf("提交目录索引失败：%w", err)
				}
			}
			t.Nodes[w.parent].Flags &^= flagBlocked
			if control != nil {
				control.addIndexedFiles(indexedFiles)
			}
			queue = append(queue, children...)
		}
		if progress != nil {
			progress(len(t.Nodes) - 1)
		}
	}
	for i, n := range t.Nodes {
		if n.Flags&flagBlocked != 0 && (i == 0 || t.Nodes[n.Parent].Flags&flagBlocked == 0) {
			issue(t.path(root, uint32(i)), errors.New("此目录权限尚未恢复，结果暂不发布"))
		}
	}
	if err := sortTree(ctx, t); err != nil {
		return result, err
	}
	return result, nil
}

func sortTree(ctx context.Context, t *tree) error {
	t.Order = make([]uint32, 0, len(t.Nodes)-1)
	for i := 1; i < len(t.Nodes); i++ {
		if err := cancelled(ctx, i); err != nil {
			return err
		}
		t.Nodes[i].Flags |= t.Nodes[t.Nodes[i].Parent].Flags & (flagBlocked | flagHidden)
		t.Nodes[i].Mask = nameMask(t.Nodes[i].Fold)
		t.Order = append(t.Order, uint32(i))
	}
	// ponytail: sort once per published scan; use a merged delta if measured update
	// cost exceeds the budget. Queries never sort the entire index.
	sort.Slice(t.Order, func(i, j int) bool {
		a, b := t.Order[i], t.Order[j]
		if t.Nodes[a].Fold != t.Nodes[b].Fold {
			return t.Nodes[a].Fold < t.Nodes[b].Fold
		}
		return a < b
	})
	return ctx.Err()
}

func validateRoots(roots []Root) ([]Root, error) {
	if len(roots) > maxRoots {
		return nil, errors.New("最多添加 32 个索引范围")
	}
	out := make([]Root, 0, len(roots))
	for _, r := range roots {
		if !filepath.IsAbs(r.Path) || strings.TrimSpace(r.Path) == "" {
			return nil, errors.New("请选择绝对目录路径")
		}
		p, err := filepath.EvalSymlinks(filepath.Clean(r.Path))
		if err != nil {
			return nil, err
		}
		i, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !i.IsDir() {
			return nil, errors.New("索引范围必须为目录")
		}
		if networkPath(p) {
			return nil, errors.New("首期仅支持本地目录和本地磁盘")
		}
		for _, other := range out {
			if within(other.Path, p) || within(p, other.Path) {
				return nil, errors.New("索引范围不能重复或互相包含")
			}
		}
		r.Path = p
		r.ID = rootID(p)
		out = append(out, r)
	}
	return out, nil
}
