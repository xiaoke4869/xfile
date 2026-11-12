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

func NewArchiveTask(p ArchivePlan, directory string) Task {
	t := Task{ID: filepath.Base(directory), Operation: "archive", Directory: directory, Status: "running", Phase: "准备归档", Started: time.Now(), Total: len(p.Files), Bytes: p.Bytes, Items: []OperationItem{}, States: []FileState{}}
	for _, f := range p.Files {
		t.Items = append(t.Items, OperationItem{Source: f.Source, Target: f.Target, Error: "尚未执行"})
		t.States = append(t.States, FileState{Source: f.Source, Target: f.Target, State: "planned"})
	}
	return t
}

// RunArchive uses fixed destinations and the existing verified cross-volume mover.
// A synced intent precedes each mutation; interrupted tasks require manual review.
func RunArchive(ctx context.Context, p ArchivePlan, t Task, update func(Task)) (task Task) {
	task = t
	journal, err := os.OpenFile(filepath.Join(t.Directory, "operations.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		task.Status = "failed"
		task.Error = err.Error()
		task.Finished = time.Now()
		_ = AtomicJSON(filepath.Join(t.Directory, "summary.json"), task)
		update(task)
		return
	}
	defer journal.Close()
	lastCheckpoint := time.Time{}
	persist := func(index int, state string) error {
		task.States[index].State = state
		if err := json.NewEncoder(journal).Encode(struct {
			Index int       `json:"index"`
			File  FileState `json:"file"`
		}{index, task.States[index]}); err != nil {
			return err
		}
		if err := journal.Sync(); err != nil {
			return err
		}
		if time.Since(lastCheckpoint) >= 2*time.Second {
			if err := AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
				return err
			}
			lastCheckpoint = time.Now()
		}
		update(task)
		return nil
	}
	journalFailed := false
	for i, f := range p.Files {
		if err = CheckContext(ctx); err != nil {
			task.Status = "cancelled"
			break
		}
		task.Current = f.Source
		task.Phase = "归档与校验"
		task.CopyBytes = 0
		update(task)
		moveErr := func() error {
			if err := checkSource(f); err != nil {
				return err
			}
			sum, err := HashFile(ctx, f.Source)
			if err != nil {
				return err
			}
			task.States[i].SHA256 = sum
			save := func(state string) error {
				err := persist(i, state)
				if err != nil {
					journalFailed = true
				}
				return err
			}
			if err = save("intent_logged"); err != nil {
				return err
			}
			if err = makeParents(f.Target); err != nil {
				return err
			}
			if err = checkSource(f); err != nil {
				return err
			}
			if err = CheckContext(ctx); err != nil {
				return err
			}
			err = MoveExclusive(f.Source, f.Target)
			if err != nil && CrossDevice(err) {
				return copyVerified(ctx, f, &task.States[i], sum, save, func(bytes int64) { task.CopyBytes = bytes; update(task) })
			}
			if err != nil {
				return err
			}
			if err = save("destination_committed"); err != nil {
				return err
			}
			actual, err := HashFile(context.Background(), f.Target)
			if err != nil {
				return err
			}
			if actual != sum {
				return errors.New("移动后内容变化，文件保留在目标位置，请人工核对")
			}
			return nil
		}()
		if moveErr == nil {
			if _, err := os.Lstat(f.Source); !os.IsNotExist(err) {
				moveErr = errors.New("源路径仍存在或无法核对，请检查来源与目标")
			}
		}
		task.CopyBytes = 0
		if moveErr == nil {
			task.Moved++
			task.DoneBytes += f.Size
			task.Items[i].Error = ""
		} else {
			task.Items[i].Error = moveErr.Error()
			task.States[i].Error = moveErr.Error()
			if task.States[i].State == "destination_committed" {
				task.Unknown++
				if _, err := os.Lstat(f.Source); err == nil {
					task.Retained++
				}
			} else if _, err := os.Lstat(f.Source); os.IsNotExist(err) {
				task.Unknown++
			}
		}
		state := "completed"
		if moveErr != nil {
			state = "failed"
		}
		if err := persist(i, state); err != nil {
			journalFailed = true
			task.Error = err.Error()
		}
		if journalFailed {
			task.Status = "needs_review"
			break
		}
		if errors.Is(moveErr, context.Canceled) {
			task.Status = "cancelled"
			break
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
		if task.Unknown > 0 {
			task.Status = "needs_review"
		}
	}
	for i := range task.Items {
		if task.Items[i].Error == "尚未执行" && task.Status == "cancelled" {
			task.Items[i].Error = "已取消，未执行"
		}
		if _, err := os.Lstat(task.Items[i].Source); err == nil {
			task.Remaining++
		}
	}
	task.Finished = time.Now()
	task.Phase = "已结束"
	task.Current = ""
	rows := [][]string{{"来源路径", "目标路径", "错误"}}
	for _, item := range task.Items {
		rows = append(rows, []string{item.Source, item.Target, item.Error})
	}
	report := fmt.Sprintf("# XFile 按属性归档\n\n状态：%s\n\n完成：%d / %d\n\n来源：%s\n\n目标：%s\n\n逐项结果见 moves.csv；中断后请根据日志手动核对，不会自动回滚。\n", task.Status, task.Moved, task.Total, p.Config.Source, p.Config.Target)
	if err := errors.Join(writeCSV(filepath.Join(task.Directory, "moves.csv"), rows), os.WriteFile(filepath.Join(task.Directory, "report.md"), []byte(report), 0600)); err != nil {
		task.Status = "needs_review"
		task.Error = err.Error()
	}
	if err := AtomicJSON(filepath.Join(task.Directory, "summary.json"), task); err != nil {
		task.Status = "needs_review"
		task.Error = "保存归档结果失败，请核对文件：" + err.Error()
	}
	update(task)
	return task
}
