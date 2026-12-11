package core

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DirectoryCountResult never represents an incomplete traversal as a complete size.
type DirectoryCountResult struct {
	DirectoryCount
	Error string `json:"error,omitempty"`
}

type directoryCounter struct {
	workers int
	slots   chan struct{}
}

// Share the filesystem budget across file-list and information-window requests.
var sizeCounter = directoryCounter{workers: 4, slots: make(chan struct{}, 4)}

// CountDirectory includes hidden entries and sums regular file sizes without following links.
func CountDirectory(ctx context.Context, path string, progress func(DirectoryCount)) (DirectoryCount, error) {
	count, _, err := sizeCounter.count(ctx, path, nil, progress)
	return count, err
}

// CountDirectoryTree collects only requested descendants, without rescanning their trees.
func CountDirectoryTree(ctx context.Context, path string, targets []string, progress func(DirectoryCount)) (DirectoryCount, map[string]DirectoryCountResult, error) {
	return sizeCounter.count(ctx, path, targets, progress)
}

type countDirectoryNode struct {
	path    string
	parent  *countDirectoryNode
	count   DirectoryCount
	pending int
	err     error
}

type countDirectoryBatch struct {
	node     *countDirectoryNode
	count    DirectoryCount
	children []string
	done     bool
	err      error
}

func addDirectoryCount(a *DirectoryCount, b DirectoryCount) {
	a.Bytes += b.Bytes
	a.Files += b.Files
	a.Folders += b.Folders
}

func (scanner directoryCounter) count(ctx context.Context, path string, targets []string, progress func(DirectoryCount)) (DirectoryCount, map[string]DirectoryCountResult, error) {
	var total DirectoryCount
	results := make(map[string]DirectoryCountResult, len(targets))
	if err := ctx.Err(); err != nil {
		return total, results, err
	}
	root, err := Canonical(path)
	if err != nil {
		return total, results, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return total, results, err
	}
	if !info.IsDir() {
		return total, results, fmt.Errorf("来源不是目录：%s", root)
	}
	// Match lexical paths only: resolving a target symlink could alias a different subtree.
	wanted := make(map[string][]string, len(targets))
	original, originalErr := filepath.Abs(path)
	for _, target := range targets {
		results[target] = DirectoryCountResult{Error: "目录未完成统计或不是本次扫描中的普通子目录"}
		absolute, e := filepath.Abs(target)
		if e != nil {
			continue
		}
		relative, e := filepath.Rel(root, absolute)
		// The requested root may use a symlinked ancestor (for example /tmp on macOS).
		if originalErr == nil {
			if rel, relErr := filepath.Rel(original, absolute); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				relative, e = rel, nil
			}
		}
		if e == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			wanted[relative] = append(wanted[relative], target)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	jobs := make(chan *countDirectoryNode)
	batches := make(chan countDirectoryBatch, scanner.workers)
	var workers sync.WaitGroup
	for i := 0; i < scanner.workers; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case node := <-jobs:
					select {
					case scanner.slots <- struct{}{}:
					case <-ctx.Done():
						return
					}
					scanner.read(ctx, node, batches)
					<-scanner.slots
				}
			}
		}()
	}
	defer func() { cancel(); workers.Wait() }()
	top := &countDirectoryNode{path: root, pending: 1}
	queue := []*countDirectoryNode{top}
	remaining := 1
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return total, results, err
		}
		var dispatch chan *countDirectoryNode
		var next *countDirectoryNode
		if len(queue) > 0 {
			dispatch, next = jobs, queue[0]
		}
		select {
		case <-ctx.Done():
			return total, results, ctx.Err()
		case dispatch <- next:
			queue[0] = nil
			queue = queue[1:]
		case batch := <-batches:
			addDirectoryCount(&batch.node.count, batch.count)
			addDirectoryCount(&total, batch.count)
			if batch.err != nil && batch.node.err == nil {
				batch.node.err = batch.err
			}
			for _, path := range batch.children {
				node := &countDirectoryNode{path: path, parent: batch.node, pending: 1}
				batch.node.pending++
				queue = append(queue, node)
				remaining++
			}
			if progress != nil && batch.count != (DirectoryCount{}) {
				progress(total)
			}
			if batch.done {
				remaining--
				// Release completed subtrees immediately; keep only the active frontier.
				for node := batch.node; node != nil; node = node.parent {
					node.pending--
					if node.pending != 0 {
						break
					}
					if len(wanted) > 0 {
						relative, _ := filepath.Rel(root, node.path)
						for _, target := range wanted[relative] {
							result := DirectoryCountResult{DirectoryCount: node.count}
							if node.err != nil {
								result.Error = node.err.Error()
							}
							results[target] = result
						}
					}
					if node.parent != nil {
						addDirectoryCount(&node.parent.count, node.count)
						if node.parent.err == nil {
							node.parent.err = node.err
						}
					}
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return total, results, err
	}

	return top.count, results, top.err
}

func (scanner directoryCounter) read(ctx context.Context, node *countDirectoryNode, batches chan<- countDirectoryBatch) {
	send := func(batch countDirectoryBatch) bool {
		select {
		case batches <- batch:
			return true
		case <-ctx.Done():
			return false
		}
	}
	finish := func(err error) { send(countDirectoryBatch{node: node, done: true, err: err}) }
	// Recheck queued directories so a replaced directory link is not traversed.
	info, err := os.Lstat(node.path)
	if err != nil {
		finish(err)
		return
	}
	if !info.IsDir() {
		finish(fmt.Errorf("目录已改变：%s", node.path))
		return
	}
	file, err := os.Open(node.path)
	if err != nil {
		finish(err)
		return
	}
	defer file.Close()
	for {
		if ctx.Err() != nil {
			return
		}
		entries, readErr := file.ReadDir(256)
		batch := countDirectoryBatch{node: node}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			if entry.IsDir() {
				batch.count.Folders++
				batch.children = append(batch.children, filepath.Join(node.path, entry.Name()))
			} else {
				batch.count.Files++
				// Links count as entries, but never contribute their target's size.
				if entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				info, err := entry.Info()
				if err != nil {
					if batch.err == nil {
						batch.err = err
					}
					continue
				}
				if info.Mode().IsRegular() {
					batch.count.Bytes += info.Size()
				}
			}
		}
		if readErr != nil {
			batch.done = true
			if readErr != io.EOF && batch.err == nil {
				batch.err = readErr
			}
		}
		if !send(batch) || batch.done {
			return
		}
	}
}
