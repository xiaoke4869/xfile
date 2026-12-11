package search

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// Test files live below the OS temporary directory, which is intentionally
// excluded in production. Tests explicitly opt back into those paths.
func disablePresets(t *testing.T, e *Engine) {
	t.Helper()
	c := e.State().SkipConfiguration
	for _, rule := range e.State().SkipRules {
		if rule.Preset {
			c.Overrides[rule.ID] = false
		}
	}
	if err := e.SaveSkips(c); err != nil {
		t.Fatal(err)
	}
}
func waitSearchRoot(t *testing.T, e *Engine, count int, status string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		roots := e.State().Roots
		if len(roots) == 1 && roots[0].Count == count && (roots[0].Status == status || status == "ready" && roots[0].Status == "partial" && roots[0].IssueCount == 0) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("index did not settle: %+v", e.State().Roots)
}
func TestSkipWholePathsAndPlatformAliases(t *testing.T) {
	for _, c := range []struct {
		platform, rule, path string
		match                bool
	}{
		{"windows", `D:\Program Files`, `d:/PROGRAM FILES/Example`, true},
		{"windows", `D:\Program Files`, `D:\Program Files copy\Example`, false},
		{"windows", `D:\Windows`, `D:\Users\me\Windows`, false},
		{"windows", `D:\Windows`, `E:\Windows`, false},
		{"windows", `D:\Windows`, `\\?\D:\Windows\System32`, true},
		{"darwin", "/private/var", "/var/log", true},
		{"darwin", "/Applications", "/System/Volumes/Data/Applications/App.app", true},
		{"darwin", "/System", "/System/Volumes/Data/Users/me/file", false},
		{"darwin", "/System", "/System/Library", true},
		{"darwin", "/Library", "/Users/me/Library/file", false},
		{"darwin", "/Library", "/Library-copy/file", false},
	} {
		if got := skipContains(skipPathKey(c.rule, c.platform), skipPathKey(c.path, c.platform)); got != c.match {
			t.Errorf("%s %q %q = %v", c.platform, c.rule, c.path, got)
		}
	}
	for _, r := range defaultSkipRules(nil) {
		if !filepath.IsAbs(r.Path) {
			t.Errorf("relative preset: %s", r.Path)
		}
		if runtime.GOOS == "darwin" && r.Path == filepath.Join(os.Getenv("HOME"), "Library") && r.Enabled {
			t.Fatal("user Library excluded by default")
		}
	}
}
func TestDynamicSkipCancelsDirectoryWithoutRestoringBaseline(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	for _, p := range []string{"target/one.txt", "target/nested/two.txt", "other/target/keep.txt", "target-copy/keep.txt"} {
		writeTestFile(t, filepath.Join(root, p))
	}
	baseline, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	active := false
	visited := []string{}
	control := &scanControl{skip: func(p string) bool { return active && within(target, p) }}
	control.begin = func(p string) (context.Context, func(int, int), func()) {
		visited = append(visited, p)
		ctx, cancel := context.WithCancel(context.Background())
		return ctx, func(d, f int) {
			if p == target {
				active = true
				cancel()
			}
		}, cancel
	}
	ctx := context.WithValue(context.Background(), scanControlKey{}, control)
	result, err := scan(ctx, root, baseline.Tree, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &skipMatcher{paths: []string{skipPathKey(target, runtime.GOOS)}}
	pruned, err := pruneSkipped(ctx, root, result.Tree, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned.Nodes) != 6 {
		t.Fatalf("incorrect retained siblings: %+v", pruned.Nodes)
	}
	for i := 1; i < len(pruned.Nodes); i++ {
		if within(target, pruned.path(root, uint32(i))) {
			t.Fatal("skipped subtree restored")
		}
	}
	if slices.Contains(visited, filepath.Join(target, "nested")) {
		t.Fatal("queued descendant was scanned")
	}
	if len(baseline.Tree.Nodes) != 10 {
		t.Fatalf("old tree was mutated: %d", len(baseline.Tree.Nodes))
	}
	// Incremental reuse must apply the same exclusions to unchanged subtrees.
	result, err = scan(ctx, root, baseline.Tree, []string{filepath.Join(root, "target-copy")}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	pruned, err = pruneSkipped(ctx, root, result.Tree, m)
	if err != nil || len(pruned.Nodes) != 6 {
		t.Fatalf("incremental skip: %v %+v", err, pruned)
	}
}
func TestSkipPersistenceSessionsRestoreAndRoot(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	target := filepath.Join(root, "target")
	writeTestFile(t, filepath.Join(target, "one.txt"))
	writeTestFile(t, filepath.Join(root, "other.txt"))
	cache, config := filepath.Join(dir, "cache"), filepath.Join(dir, "config.json")
	e, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: root}}); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 3, "ready")
	page := allResults(t, e, 1, Query{Text: "txt"})
	if page.Total != 2 {
		t.Fatal(page)
	}
	if err = e.SkipDirectory(target); err != nil {
		t.Fatal(err)
	}
	if stable, err := e.Page("test", page.Session, "", 200); err != nil || stable.Total != 2 || stable.Generation != page.Generation {
		t.Fatalf("skip changed old snapshot: %+v %v", stable, err)
	}
	for _, item := range page.Items {
		if hit, err := e.Resolve("test", item.ID); err != nil || VerifyHit(hit) != nil {
			t.Fatalf("skip blocked old result: %+v %v", hit, err)
		}
	}
	waitSearchRoot(t, e, 1, "ready")
	if page = allResults(t, e, 2, Query{Text: "txt"}); page.Total != 1 {
		t.Fatal(page)
	}
	e.Close()
	e.Wait()
	restarted, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { restarted.Close(); restarted.Wait() }()
	waitSearchRoot(t, restarted, 1, "ready")
	if !restarted.isSkipped(target) {
		t.Fatal("skip was not persisted")
	}
	c := restarted.State().SkipConfiguration
	c.Paths = nil
	if err = restarted.SaveSkips(c); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, restarted, 3, "ready")
	if err = restarted.SkipDirectory(root); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, restarted, 0, "skipped")
	if page = allResults(t, restarted, 1, Query{Text: "txt"}); page.Total != 0 {
		t.Fatal("excluded root was searchable")
	}
	c.Paths = nil
	if err = restarted.SaveSkips(c); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, restarted, 3, "ready")
	if err = restarted.SkipDirectory(filepath.Dir(root)); err == nil {
		t.Fatal("out of scope skip accepted")
	}
}
func TestSkipSaveFailureAndInvalidConfiguration(t *testing.T) {
	dir := t.TempDir()
	cache, config := filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json")
	e, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	generation := e.State().Generation
	if err = os.Mkdir(e.skipConfigPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err = e.SaveSkips(SkipConfiguration{Paths: []string{filepath.Join(dir, "custom")}}); err == nil {
		t.Fatal("failed save reported success")
	}
	if e.State().Generation != generation || len(e.State().SkipConfiguration.Paths) != 0 {
		t.Fatal("failed save changed published rules")
	}
	if err = os.Remove(e.skipConfigPath()); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(e.skipConfigPath(), []byte(`{"paths": ["relative"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	restarted, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { restarted.Close(); restarted.Wait() }()
	if restarted.State().SkipConfigError == "" {
		t.Fatal("invalid config silently discarded")
	}
	if err = restarted.SkipDirectory(dir); err == nil {
		t.Fatal("corrupt config overwritten by one-click skip")
	}
	if err = restarted.SaveSkips(SkipConfiguration{}); err != nil {
		t.Fatal(err)
	}
	if restarted.State().SkipConfigError != "" {
		t.Fatal("config error not cleared")
	}
	c, err := validateSkipConfiguration(SkipConfiguration{Paths: []string{filepath.Join(dir, "a", "child"), filepath.Join(dir, "a"), filepath.Join(dir, "ab")}}, false)
	if err != nil || len(c.Paths) != 2 {
		t.Fatalf("overlapping rule normalization: %+v %v", c, err)
	}
}
func TestDirectoryProgressAndCancellation(t *testing.T) {
	dir := t.TempDir()
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	r := &rootIndex{Root: Root{Path: dir}, dirty: make(chan watchNotice, 1)}
	e.mu.Lock()
	e.roots = []*rootIndex{r}
	e.mu.Unlock()
	ctx, report, finish := e.beginDirectory(context.Background(), r, dir)
	defer finish()
	time.Sleep(110 * time.Millisecond)
	report(4, 12)
	got := e.State().Roots[0].Scanning
	if got == nil || got.Path != dir || got.Directories != 4 || got.Files != 12 || got.Elapsed < 100 {
		t.Fatalf("incorrect progress: %+v", got)
	}
	got.Files = 999
	if e.State().Roots[0].Scanning.Files != 12 {
		t.Fatal("state leaked mutable progress")
	}
	if err = e.SkipDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("active directory read was not cancelled")
	}
	finish()
	if e.State().Roots[0].Scanning != nil {
		t.Fatal("finished directory remains visible")
	}
	history := e.State().ScanHistory
	if len(history) != 1 || history[0].Status != "skipped" || history[0].Files != 12 {
		t.Fatalf("skipped read missing from activity: %+v", history)
	}
	restoredConfig := e.State().SkipConfiguration
	restoredConfig.Paths = nil
	if err = e.SaveSkips(restoredConfig); err != nil {
		t.Fatal(err)
	}
	if e.State().ScanHistory[0].Status != "finished" {
		t.Fatal("restored directory cannot be skipped again")
	}
}

func TestRecentScanHistoryKeepsFastReadsAndActiveDirectory(t *testing.T) {
	e := &Engine{}
	r := &rootIndex{Root: Root{ID: "root", Path: "/scan"}}
	e.roots = []*rootIndex{r}
	ctx, cancel := context.WithCancel(context.Background())
	_, _, finishActive := e.beginDirectory(ctx, r, "/scan/slow")
	for i := 0; i < maxScanHistory+10; i++ {
		other := &rootIndex{Root: Root{ID: "other", Path: "/other"}}
		_, report, finish := e.beginDirectory(context.Background(), other, "/other/quick")
		report(3, 17)
		finish()
	}
	state := e.State()
	if len(state.ScanHistory) != maxScanHistory || state.ScanHistory[0].Path != "/scan/slow" || state.ScanHistory[0].Status != "reading" {
		t.Fatalf("activity bound evicted active read: %d %+v", len(state.ScanHistory), state.ScanHistory[0])
	}
	last := state.ScanHistory[len(state.ScanHistory)-1]
	if last.Status != "finished" || last.Directories != 3 || last.Files != 17 || last.ID == state.ScanHistory[0].ID {
		t.Fatalf("fast read final counts missing: %+v", last)
	}
	state.ScanHistory[0].Path = "mutated"
	if e.State().ScanHistory[0].Path != "/scan/slow" {
		t.Fatal("activity state leaked mutable data")
	}
	cancel()
	finishActive()
	before := e.State().ScanHistory[0]
	finishActive()
	after := e.State().ScanHistory[0]
	if before.Status != "cancelled" || before.Elapsed != after.Elapsed {
		t.Fatalf("cancelled read did not retain fixed duration: %+v %+v", before, after)
	}
}

func TestSkipAlsoHidesAliasEntriesAndReplacedDirectories(t *testing.T) {
	root := t.TempDir()
	target, alias := filepath.Join(root, "target"), filepath.Join(root, "alias")
	writeTestFile(t, filepath.Join(target, "inside.txt"))
	writeTestFile(t, filepath.Join(root, "target-copy", "keep.txt"))
	if err := os.Symlink(target, alias); err != nil {
		t.Skip(err)
	}
	baseline, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{skipPathKey(target, runtime.GOOS), skipPathKey(alias, runtime.GOOS)}
	slices.Sort(paths)
	matcher := &skipMatcher{paths: paths}
	check := func(tree *tree) {
		t.Helper()
		for i := 1; i < len(tree.Nodes); i++ {
			if matcher.matches(tree.path(root, uint32(i))) {
				t.Fatalf("excluded path entry remains: %s", tree.path(root, uint32(i)))
			}
		}
	}
	pruned, err := pruneSkipped(context.Background(), root, baseline.Tree, matcher)
	if err != nil {
		t.Fatal(err)
	}
	check(pruned)
	if err = os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, target)
	ctx := context.WithValue(context.Background(), scanControlKey{}, &scanControl{skip: matcher.matches})
	result, err := scan(ctx, root, baseline.Tree, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	check(result.Tree)
	if len(result.Tree.Nodes) != 3 {
		t.Fatalf("similar-prefix sibling lost: %+v", result.Tree.Nodes)
	}
}
