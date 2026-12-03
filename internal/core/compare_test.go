package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func compareFixture(t *testing.T) (CompareConfig, string) {
	t.Helper()
	root, err := Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := CompareConfig{Left: filepath.Join(root, "left"), Right: filepath.Join(root, "right"), Direction: "left_to_right", Conflict: "keep_both"}
	for _, dir := range []string{c.Left, c.Right} {
		if err = os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	return c, root
}
func compareWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func compareBuild(t *testing.T, c CompareConfig) *ComparePlan {
	t.Helper()
	p, err := BuildComparePlan(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func compareRun(t *testing.T, p *ComparePlan, root string, ctx context.Context, update func(Task)) Task {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprintf("logs-%d", time.Now().UnixNano()))
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	task := NewCompareTask(p, dir)
	if err := AtomicJSON(filepath.Join(dir, "plan.json"), p); err != nil {
		t.Fatal(err)
	}
	return RunCompare(ctx, p, task, update)
}
func TestCompareContentNamingAndCopy(t *testing.T) {
	c, root := compareFixture(t)
	compareWrite(t, c.Left, "report.txt", "left")
	compareWrite(t, c.Right, "report.txt", "rght")
	compareWrite(t, c.Right, "report__2.txt", "old")
	compareWrite(t, c.Left, "report__3.txt", "keep")
	compareWrite(t, c.Left, "same.txt", "same")
	compareWrite(t, c.Right, "same.txt", "same")
	compareWrite(t, c.Left, "new/.hidden", "secret")
	compareWrite(t, c.Right, "target-only", "stay")
	if err := os.Mkdir(filepath.Join(c.Left, "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(c.Right, "same.txt"), time.Unix(10, 0), time.Unix(10, 0)); err != nil {
		t.Fatal(err)
	}
	p := compareBuild(t, c)
	if p.Summary.Same != 1 || p.Summary.Different != 1 || p.Summary.CopyFiles != 3 || p.Summary.CreateDirectories != 2 || len(p.Issues) != 0 {
		t.Fatalf("wrong plan: %+v %v", p.Summary, p.Issues)
	}
	if p.ID != compareBuild(t, c).ID {
		t.Fatal("unstable plan fingerprint")
	}
	found := false
	for _, a := range p.Actions {
		if a.Source == filepath.Join(c.Left, "report.txt") {
			found = filepath.Base(a.Target) == "report__4.txt"
		}
	}
	if !found {
		t.Fatal("suffix allocation stole a source name")
	}
	task := compareRun(t, p, root, context.Background(), func(Task) {})
	if task.Status != "succeeded" || task.Moved != 5 {
		t.Fatalf("copy failed: %+v", task)
	}
	for rel, want := range map[string]string{"report.txt": "rght", "report__2.txt": "old", "report__3.txt": "keep", "report__4.txt": "left", "new/.hidden": "secret", "target-only": "stay"} {
		data, err := os.ReadFile(filepath.Join(c.Right, rel))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", rel, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(c.Right, "empty")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(c.Left, "report.txt")); string(data) != "left" {
		t.Fatal("source changed")
	}
	for _, name := range []string{"summary.json", "operations.jsonl", "moves.csv", "report.md"} {
		if _, err := os.Stat(filepath.Join(task.Directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(c.Right)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".xfile-") {
			t.Fatal("staging was not cleaned")
		}
	}
}
func TestCompareSkipReverseAndBlocking(t *testing.T) {
	c, _ := compareFixture(t)
	compareWrite(t, c.Left, "diff", "aa")
	compareWrite(t, c.Right, "diff", "bb")
	compareWrite(t, c.Right, "only", "right")
	c.Conflict = "skip"
	c.Direction = "right_to_left"
	p := compareBuild(t, c)
	if p.Summary.Skipped != 1 || len(p.Actions) != 1 || p.Actions[0].Target != filepath.Join(c.Left, "only") {
		t.Fatalf("reverse/skip: %+v", p)
	}
	compareWrite(t, c.Right, "dir", "file")
	if err := os.Mkdir(filepath.Join(c.Left, "dir"), 0755); err != nil {
		t.Fatal(err)
	}
	p = compareBuild(t, c)
	if len(p.Issues) != 1 {
		t.Fatal("type conflict not blocking", p.Issues)
	}
	c.Right = c.Left
	if _, err := BuildComparePlan(context.Background(), c); err == nil {
		t.Fatal("same roots accepted")
	}
	c.Right = filepath.Join(c.Left, "dir")
	if _, err := BuildComparePlan(context.Background(), c); err == nil {
		t.Fatal("nested roots accepted")
	}
}
func TestCompareLinksAndNameConflicts(t *testing.T) {
	c, _ := compareFixture(t)
	compareWrite(t, c.Left, "file", "copy")
	if err := os.Symlink("missing", filepath.Join(c.Right, "file")); err != nil {
		t.Skip(err)
	}
	p := compareBuild(t, c)
	if len(p.Issues) != 1 || p.Summary.Excluded != 1 {
		t.Fatal("excluded path occupancy lost", p)
	}
	if err := os.Symlink(c.Left, filepath.Join(filepath.Dir(c.Left), "alias")); err != nil {
		t.Fatal(err)
	}
	alias := c
	alias.Left = filepath.Join(filepath.Dir(c.Left), "alias")
	if _, err := BuildComparePlan(context.Background(), alias); err == nil {
		t.Fatal("link root accepted")
	}
	if !CaseSensitive(c.Right) {
		compareWrite(t, c.Left, "Case.txt", "x")
		compareWrite(t, c.Right, "case.txt", "y")
		p = compareBuild(t, c)
		if len(p.Issues) < 3 {
			t.Fatal("case collision not detected", p.Issues)
		}
	}
}
func TestCompareCancellationChangesAndExclusiveCommit(t *testing.T) {
	for _, scenario := range []string{"stale", "race", "cancel", "journal"} {
		t.Run(scenario, func(t *testing.T) {
			c, root := compareFixture(t)
			compareWrite(t, c.Left, "a", "aa")
			compareWrite(t, c.Left, "b", "bb")
			p := compareBuild(t, c)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			changed := false
			update := func(task Task) {
				if changed {
					return
				}
				if scenario == "race" && task.Phase == "复制合并与校验" {
					changed = true
					compareWrite(t, c.Right, "a", "raced")
				}
				if scenario == "cancel" && task.Moved > 0 {
					changed = true
					cancel()
				}
			}
			if scenario == "stale" {
				info, _ := os.Stat(filepath.Join(c.Left, "a"))
				compareWrite(t, c.Left, "a", "xx")
				_ = os.Chtimes(filepath.Join(c.Left, "a"), info.ModTime(), info.ModTime())
			}
			if scenario == "journal" {
				ctx2, stop := context.WithCancel(ctx)
				stop()
				ctx = ctx2
			}
			result := compareRun(t, p, root, ctx, update)
			switch scenario {
			case "stale":
				if result.Status != "stale_plan" || result.Moved != 0 {
					t.Fatal(result)
				}
			case "race":
				if result.Status != "stale_plan" || result.Moved != 0 {
					t.Fatal(result)
				}
				b, _ := os.ReadFile(filepath.Join(c.Right, "a"))
				if string(b) != "raced" {
					t.Fatal("overwrote concurrent target")
				}
			case "cancel":
				if result.Status != "cancelled" || result.Moved < 1 {
					t.Fatal(result)
				}
			case "journal":
				if result.Status != "cancelled" || result.Moved != 0 {
					t.Fatal(result)
				}
			}
			if b, _ := os.ReadFile(filepath.Join(c.Left, "b")); string(b) != "bb" {
				t.Fatal("source removed")
			}
		})
	}
}
func TestCompareBudgetAndCancelledScan(t *testing.T) {
	c, _ := compareFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildComparePlan(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for i := 0; i <= CompareScanLimit; i++ {
		if err := os.Mkdir(filepath.Join(c.Left, fmt.Sprintf("%05d", i)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := BuildComparePlan(context.Background(), c); err == nil || !strings.Contains(err.Error(), "10000") {
		t.Fatal("budget not enforced", err)
	}
}

func TestCompareJournalFailurePreventsUserWrites(t *testing.T) {
	c, root := compareFixture(t)
	compareWrite(t, c.Left, "a", "keep")
	p := compareBuild(t, c)
	dir := filepath.Join(root, "logs")
	if err := os.MkdirAll(filepath.Join(dir, "operations.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	task := RunCompare(context.Background(), p, NewCompareTask(p, dir), func(Task) {})
	if task.Status != "failed" || task.Moved != 0 {
		t.Fatal(task)
	}
	if _, err := os.Stat(filepath.Join(c.Right, "a")); !os.IsNotExist(err) {
		t.Fatal("journal failure still wrote destination", err)
	}
	if data, _ := os.ReadFile(filepath.Join(c.Left, "a")); string(data) != "keep" {
		t.Fatal("source was modified")
	}
}
