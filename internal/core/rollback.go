package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type OperationRollback struct {
	Status    string    `json:"status"`
	Total     int       `json:"total"`
	Completed int       `json:"completed"`
	Error     string    `json:"error,omitempty"`
	Started   time.Time `json:"started"`
	Finished  time.Time `json:"finished"`
}

type RollbackStep struct {
	Index    int    `json:"index"`
	Current  string `json:"current"`
	Original string `json:"original"`
}

type RollbackPreview struct {
	TaskID    string         `json:"taskId"`
	Items     []RollbackStep `json:"items"`
	Completed int            `json:"completed"`
}

// The digest includes every relative name, content and persistent filesystem identity.
// Directory mtimes are excluded: moving selected children legitimately changes them.
func OperationFingerprint(ctx context.Context, path string) (string, error) {
	if err := CheckParents(filepath.Dir(path)); err != nil {
		return "", err
	}
	nodes, err := entrySnapshot(ctx, path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	for i := range nodes {
		node := &nodes[i]
		p := filepath.Join(path, node.relative)
		identity, err := rollbackIdentity(p, node.info)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%q\x00%d\x00%q\x00", node.relative, node.info.Mode(), identity)
		if !node.info.IsDir() {
			fmt.Fprintf(hash, "%d\x00%d\x00%q\x00", node.info.Size(), node.info.ModTime().UnixNano(), node.link)
			if node.info.Mode().IsRegular() {
				node.hash, err = HashFile(ctx, p)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(hash, "%q\x00", node.hash)
			}
		}
	}
	if err = verifyEntry(ctx, path, nodes); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func rollbackCurrent(item OperationItem) string {
	if item.RollbackCurrent != "" {
		return item.RollbackCurrent
	}
	return item.Target
}

func RollbackOrder(items []OperationItem) ([]RollbackStep, error) {
	steps := []RollbackStep{}
	for i, item := range items {
		if item.RollbackState == "in_progress" || item.RollbackState == "needs_review" {
			return nil, errors.New("回滚项目的执行结果不确定，请先手动核对文件；禁止自动重试")
		}
		if !item.Changed || item.Error != "" || item.Source == item.Target || item.RollbackState == "completed" {
			continue
		}
		if item.Fingerprint == "" || item.Order <= 0 {
			return nil, errors.New("记录缺少文件校验信息，无法安全回滚")
		}
		current := rollbackCurrent(item)
		if !filepath.IsAbs(current) || !filepath.IsAbs(item.Source) || filepath.Clean(current) != current || filepath.Clean(item.Source) != item.Source || filepath.Dir(current) == current || filepath.Dir(item.Source) == item.Source {
			return nil, errors.New("回滚路径无效")
		}
		steps = append(steps, RollbackStep{Index: i, Current: current, Original: item.Source})
	}
	sort.SliceStable(steps, func(i, j int) bool { return items[steps[i].Index].Order > items[steps[j].Index].Order })
	if len(steps) == 0 {
		return nil, errors.New("没有可回滚的成功变更；旧记录或已完成回滚不支持重复执行")
	}
	return steps, nil
}

func rebaseRollbackPath(path, from, to string) string {
	if Within(from, path) {
		relative, _ := filepath.Rel(from, path)
		return filepath.Join(to, relative)
	}
	return path
}

// Resolve a future path against the unchanged filesystem during the all-item preflight.
func initialRollbackPath(path string, previous []RollbackStep) string {
	for i := len(previous) - 1; i >= 0; i-- {
		path = rebaseRollbackPath(path, previous[i].Original, previous[i].Current)
	}
	return path
}

func CheckRollback(ctx context.Context, items []OperationItem) ([]RollbackStep, error) {
	steps, err := RollbackOrder(items)
	if err != nil {
		return nil, err
	}
	for i := range steps {
		step := &steps[i]
		// Each item's recorded current path still refers to the filesystem before preflight.
		current := rollbackCurrent(items[step.Index])
		fingerprint, err := OperationFingerprint(ctx, current)
		if err != nil {
			return nil, fmt.Errorf("当前项目无法校验 %s：%w", current, err)
		}
		if fingerprint != items[step.Index].Fingerprint {
			return nil, fmt.Errorf("项目已变化或被替换，回滚已中断：%s", current)
		}
		// Earlier reverse steps restore ancestors before their selected children.
		for _, previous := range steps[:i] {
			step.Current = rebaseRollbackPath(step.Current, previous.Current, previous.Original)
		}
		parent := initialRollbackPath(filepath.Dir(step.Original), steps[:i])
		if err = checkRollbackParent(parent); err != nil {
			return nil, err
		}
		for _, directory := range []string{parent, filepath.Dir(current)} {
			if err = rollbackDirectoryAccess(directory); err != nil {
				return nil, fmt.Errorf("目录没有回滚所需的写入权限，回滚已中断：%s：%w", directory, err)
			}
		}
		original := initialRollbackPath(step.Original, steps[:i])
		if err = checkRollbackTarget(current, original); err != nil {
			return nil, err
		}
	}
	return steps, nil
}

func checkRollbackParent(parent string) error {
	if err := CheckParents(parent); err != nil {
		return err
	}
	info, err := os.Stat(parent)
	if err != nil {
		return fmt.Errorf("原目录不存在或无法访问，回滚已中断（不会自动创建）：%s：%w", parent, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("原目录已不是文件夹，回滚已中断：%s", parent)
	}
	return nil
}

func caseOnlyRename(source, target string) bool {
	if filepath.Dir(source) != filepath.Dir(target) || source == target || CaseSensitive(filepath.Dir(source)) {
		return false
	}
	key := ProbeNameKey(filepath.Dir(source))
	if key(source) != key(target) {
		return false
	}
	a, e1 := os.Lstat(source)
	b, e2 := os.Lstat(target)
	return e1 == nil && e2 == nil && os.SameFile(a, b)
}

func checkRollbackTarget(source, target string) error {
	if _, err := os.Lstat(target); err == nil {
		if caseOnlyRename(source, target) {
			return nil
		}
		return fmt.Errorf("原路径已存在，回滚已中断（不会覆盖或自动编号）：%s", target)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Advance pending child paths only after the parent reverse step is durably recorded.
func AdvanceRollback(items []OperationItem, step RollbackStep) {
	items[step.Index].RollbackState = "completed"
	for i := range items {
		if items[i].Changed && items[i].RollbackState != "completed" {
			items[i].RollbackCurrent = rebaseRollbackPath(rollbackCurrent(items[i]), step.Current, step.Original)
		}
	}
}

// MoveRollbackEntry never creates the original directory and never invents a target name.
// uncertain means a published copy or partially moved entry needs manual inspection.
func MoveRollbackEntry(ctx context.Context, source, target, fingerprint string) (uncertain bool, err error) {
	if err = CheckContext(ctx); err != nil {
		return false, err
	}
	if err = checkRollbackParent(filepath.Dir(target)); err != nil {
		return false, err
	}
	if err = checkRollbackTarget(source, target); err != nil {
		return false, err
	}
	actual, err := OperationFingerprint(ctx, source)
	if err != nil {
		return false, err
	}
	if actual != fingerprint {
		return false, fmt.Errorf("项目已变化或被替换：%s", source)
	}
	if caseOnlyRename(source, target) {
		err = renameCase(source, target)
		return err != nil, err
	}
	err = MoveExclusive(source, target)
	if err == nil {
		return false, nil
	}
	if !CrossDevice(err) {
		return false, err
	}
	return rollbackByCopy(ctx, source, target, fingerprint)
}

func rollbackByCopy(ctx context.Context, source, target, fingerprint string) (bool, error) {
	staging, err := os.MkdirTemp(filepath.Dir(target), ".xfile-rollback-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(staging)
	staged := filepath.Join(staging, "item")
	nodes, err := copyEntry(ctx, source, staged)
	if err != nil {
		return false, err
	}
	actual, err := OperationFingerprint(ctx, source)
	if err != nil {
		return false, err
	}
	if actual != fingerprint {
		return false, errors.New("来源在复制期间发生变化，已保留")
	}
	if err = verifyEntry(ctx, source, nodes); err != nil {
		return false, err
	}
	if err = checkRollbackParent(filepath.Dir(target)); err != nil {
		return false, err
	}
	if err = MoveExclusive(staged, target); err != nil {
		return false, err
	}
	if err = verifyEntry(ctx, source, nodes); err != nil {
		return true, fmt.Errorf("原位置已保存副本，当前项目保留，需手动核对：%w", err)
	}
	for i := len(nodes) - 1; i >= 0; i-- {
		path := filepath.Join(source, nodes[i].relative)
		if err = checkEntryNode(ctx, path, nodes[i]); err == nil {
			err = os.Remove(path)
		}
		if err != nil {
			return true, fmt.Errorf("原位置已保存副本，部分当前项目保留，需手动核对：%w", err)
		}
	}
	return false, nil
}
