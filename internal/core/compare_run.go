package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var errCompareStale = errors.New("来源或目标路径已变化，请重新对比")

func NewCompareTask(p *ComparePlan, directory string) Task {
	t := Task{ID: filepath.Base(directory), Operation: "compare_merge", Directory: directory, Status: "running", Phase: "执行前重新核对", Started: time.Now(), Total: len(p.Actions), Bytes: p.Summary.CopyBytes, Items: []OperationItem{}, States: []FileState{}}
	for _, a := range p.Actions {
		t.Items = append(t.Items, OperationItem{Source: a.Source, Target: a.Target, Error: "尚未执行"})
		t.States = append(t.States, FileState{Source: a.Source, Target: a.Target, SHA256: a.SHA256, State: "planned"})
	}
	return t
}

// RunCompare never removes sources or chooses another destination at execution time.
func RunCompare(ctx context.Context, p *ComparePlan, t Task, update func(Task)) (task Task) {
	task = t
	defer func() {
		task.Finished = time.Now()
		task.Phase = "已结束"
		task.Current = ""
		task.CopyBytes = 0
		rows := [][]string{{"操作", "来源路径", "目标路径", "状态", "错误"}}
		for i, a := range p.Actions {
			rows = append(rows, []string{a.Kind, a.Source, a.Target, task.States[i].State, task.Items[i].Error})
		}
		report := fmt.Sprintf("# XFile 双目录对比与合并\n\n状态：%s\n\n完成：%d / %d 个项目\n\n复制完成字节：%d\n\n跳过同名：%d\n\n来源始终保留；不会覆盖目标。取消或中断不自动回滚，逐项结果见 moves.csv 和 operations.jsonl。\n\n错误：%s\n", task.Status, task.Moved, task.Total, task.DoneBytes, p.Summary.Skipped, task.Error)
		if err := errors.Join(writeCSV(filepath.Join(t.Directory, "moves.csv"), rows), os.WriteFile(filepath.Join(t.Directory, "report.md"), []byte(report), 0600)); err != nil {
			task.Status = "needs_review"
			task.Error = errors.Join(errors.New(task.Error), err).Error()
		}
		if err := AtomicJSON(filepath.Join(t.Directory, "summary.json"), task); err != nil {
			task.Status = "needs_review"
			task.Error = "保存结果失败，请人工核对：" + err.Error()
		}
		update(task)
	}()
	if p.ID == "" || len(p.Issues) > 0 || len(p.Actions) == 0 || len(p.nodes) == 0 {
		task.Status = "failed"
		task.Error = "没有完整、可执行的对比计划"
		return
	}
	update(task)
	if err := ValidateComparePlan(ctx, p); err != nil {
		task.Status = "stale_plan"
		if errors.Is(err, context.Canceled) {
			task.Status = "cancelled"
		}
		task.Error = err.Error()
		return
	}
	// Account separately for destinations on different mounted filesystems.
	needed, available := map[string]uint64{}, map[string]uint64{}
	for _, a := range p.Actions {
		if a.Kind == "copy" {
			volume, space, err := DiskInfo(filepath.Dir(a.Target))
			if err != nil {
				task.Status = "failed"
				task.Error = err.Error()
				return
			}
			needed[volume] += uint64(a.Size)
			if old, ok := available[volume]; !ok || space < old {
				available[volume] = space
			}
		}
	}
	for volume, size := range needed {
		if size > available[volume] {
			task.Status = "failed"
			task.Error = "目标可用空间不足，尚未复制文件"
			return
		}
	}
	journal, err := os.OpenFile(filepath.Join(t.Directory, "operations.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		task.Status = "failed"
		task.Error = err.Error()
		return
	}
	defer journal.Close()
	lastCheckpoint, lastUpdate := time.Time{}, time.Time{}
	publish := func(force bool) {
		if force || time.Since(lastUpdate) >= 100*time.Millisecond {
			update(task)
			lastUpdate = time.Now()
		}
	}
	persist := func(index int, state string) error {
		task.States[index].State = state
		record := struct {
			Index int       `json:"index"`
			Kind  string    `json:"kind"`
			File  FileState `json:"file"`
			Time  time.Time `json:"time"`
		}{index, p.Actions[index].Kind, task.States[index], time.Now()}
		if err := json.NewEncoder(journal).Encode(record); err != nil {
			return err
		}
		if err := journal.Sync(); err != nil {
			return err
		}
		if time.Since(lastCheckpoint) >= 2*time.Second {
			if err := AtomicJSON(filepath.Join(t.Directory, "summary.json"), task); err != nil {
				return err
			}
			lastCheckpoint = time.Now()
		}
		publish(false)
		return nil
	}
	directories := map[string]*compareNode{}
	for path, n := range p.nodes {
		if n.side.Kind == "directory" {
			directories[path] = n
		}
	}
	checkDirectoryChain := func(path string) error {
		for cur := filepath.Dir(path); ; cur = filepath.Dir(cur) {
			if n := directories[cur]; n != nil {
				if e := compareNodeIntact(n, false); e != nil {
					return errors.Join(errCompareStale, e)
				}
			}
			if filepath.Dir(cur) == cur {
				break
			}
		}
		return compareCheckParents(filepath.Dir(path))
	}
	failedDirectories := []string{}
	for i, a := range p.Actions {
		dependent := false
		for _, path := range failedDirectories {
			if Within(path, a.Target) {
				dependent = true
				break
			}
		}
		if dependent {
			task.States[i].State = "not_executed"
			task.Items[i].Error = "父目录创建失败，未执行"
			continue
		}
		if err = CheckContext(ctx); err != nil {
			task.Status = "cancelled"
			break
		}
		task.Current = a.Source
		task.Phase = "复制合并与校验"
		task.CopyBytes = 0
		publish(true)
		committed, journalFailed := false, false
		save := func(state string) error {
			e := persist(i, state)
			if e != nil {
				journalFailed = true
			}
			return e
		}
		operationErr := func() error {
			if err := compareNodeIntact(p.nodes[a.Source], true); err != nil {
				return errors.Join(errCompareStale, err)
			}
			if err := checkDirectoryChain(a.Source); err != nil {
				return err
			}
			if err := checkDirectoryChain(a.Target); err != nil {
				return err
			}
			if _, err := os.Lstat(a.Target); !os.IsNotExist(err) {
				return errors.Join(errCompareStale, err)
			}
			if err := save("intent_logged"); err != nil {
				return err
			}
			if a.Kind == "mkdir" {
				if err := os.Mkdir(a.Target, 0755); err != nil {
					if os.IsExist(err) {
						return errors.Join(errCompareStale, err)
					}
					return err
				}
				committed = true
				info, err := os.Lstat(a.Target)
				if err != nil {
					return err
				}
				directories[a.Target] = &compareNode{info: info, side: CompareSide{Path: a.Target, Kind: "directory"}}
				return save("destination_committed")
			}
			staging, err := os.MkdirTemp(filepath.Dir(a.Target), ".xfile-compare-")
			if err != nil {
				return err
			}
			stageInfo, err := os.Lstat(staging)
			if err != nil {
				return err
			}
			stage := filepath.Join(staging, "item")
			task.States[i].Temp = staging
			if err = save("copying"); err == nil {
				var sum string
				sum, err = copyEntryFile(ctx, a.Source, stage, p.nodes[a.Source].info, func(n int64) { task.CopyBytes = n; publish(false) })
				if err == nil && sum != a.SHA256 {
					err = errors.Join(errCompareStale, errors.New("复制期间来源内容变化，副本未提交"))
				}
				if err == nil {
					err = compareNodeIntact(p.nodes[a.Source], true)
					if err != nil {
						err = errors.Join(errCompareStale, err)
					}
				}
				if err == nil {
					err = save("staged_verified")
				}
				if err == nil {
					err = CheckContext(ctx)
				}
				if err == nil {
					err = checkDirectoryChain(a.Target)
				}
				if err == nil {
					err = MoveExclusive(stage, a.Target)
					if os.IsExist(err) {
						err = errors.Join(errCompareStale, err)
					} else if err == nil {
						committed = true
						err = save("destination_committed")
					}
				}
				if err == nil {
					verifyCtx, cancel := context.WithTimeout(context.Background(), CompareHashTimeout)
					actual, verifyErr := HashFile(verifyCtx, a.Target)
					cancel()
					if verifyErr != nil {
						err = verifyErr
					} else if actual != a.SHA256 {
						err = errors.New("提交后内容校验失败，请人工核对目标文件")
					}
				}
			}
			// Remove only this private staging file and directory, never a committed target.
			current, cleanErr := os.Lstat(staging)
			if cleanErr == nil && os.SameFile(stageInfo, current) && !compareReparse(staging, current) {
				if e := os.Remove(stage); e != nil && !os.IsNotExist(e) {
					cleanErr = e
				}
				cleanErr = errors.Join(cleanErr, os.Remove(staging))
			} else if cleanErr == nil {
				cleanErr = errors.New("临时目录被替换，保留现场以便核对")
			}
			if cleanErr != nil {
				journalFailed = true
				err = errors.Join(err, fmt.Errorf("清理临时路径 %s 失败：%w", staging, cleanErr))
			} else {
				task.States[i].Temp = ""
			}
			return err
		}()
		task.CopyBytes = 0
		if operationErr == nil {
			if err = save("completed"); err != nil {
				operationErr = err
			} else {
				task.Items[i].Error = ""
				task.Moved++
				task.DoneBytes += a.Size
			}
		}
		if operationErr != nil {
			if a.Kind == "mkdir" {
				failedDirectories = append(failedDirectories, a.Target)
			}
			task.Items[i].Error = operationErr.Error()
			task.States[i].Error = operationErr.Error()
			task.Error = operationErr.Error()
			state := "failed"
			if errors.Is(operationErr, context.Canceled) {
				state = "cancelled"
			}
			if committed {
				state = "needs_review"
				task.Unknown++
			}
			if e := save(state); e != nil {
				journalFailed = true
				task.Error = errors.Join(operationErr, e).Error()
			}
			if journalFailed || committed {
				task.Status = "needs_review"
				break
			}
			if errors.Is(operationErr, context.Canceled) {
				task.Status = "cancelled"
				break
			}
			if errors.Is(operationErr, errCompareStale) {
				task.Status = "stale_plan"
				if task.Moved > 0 {
					task.Status = "partial_failed"
				}
				break
			}
		}
	}
	if task.Status == "running" {
		task.Status = "succeeded"
		if task.Moved < task.Total {
			task.Status = "failed"
			if task.Moved > 0 {
				task.Status = "partial_failed"
			}
		}
	}
	for i := range task.Items {
		if task.States[i].State == "planned" {
			task.States[i].State = "not_executed"
			task.Items[i].Error = "未执行"
		}
	}
	return task
}
