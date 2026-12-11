package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

func testStoreRoot(t *testing.T, s *indexStore, path string) Root {
	t.Helper()
	volume, err := volumeID(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	object, err := pathObjectID(path, info)
	if err != nil {
		t.Fatal(err)
	}
	r := Root{ID: rootID(path), Path: path}
	if err = s.prepareRoot(context.Background(), r, volume, object); err != nil {
		t.Fatal(err)
	}
	return r
}

func storedScan(t *testing.T, s *indexStore, root Root, dirty []string, resume bool, begin func(string) (context.Context, func(int, int), func())) (scanResult, error) {
	t.Helper()
	ctx := context.Background()
	old, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	complete, err := s.preparePass(ctx, root, dirty, resume)
	if err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, scanControlKey{}, &scanControl{store: s, rootID: root.ID, complete: complete, begin: begin})
	return scan(ctx, root.Path, old, dirty, "", nil)
}

func treePaths(root string, t *tree) []string {
	paths := []string{}
	for i := 1; i < len(t.Nodes); i++ {
		paths = append(paths, t.path(root, uint32(i)))
	}
	sort.Strings(paths)
	return paths
}

func TestStoredTraversalResumesOnlyUnfinishedDirectories(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	for _, name := range []string{"first/a.txt", "second/nested/b.txt", ".private/secret.txt", ".keep.txt"} {
		writeTestFile(t, filepath.Join(path, name))
	}
	dbPath := filepath.Join(dir, "search", "index.db")
	s, _, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	root := testStoreRoot(t, s, path)
	// Commit the root and one child, then interrupt before reading another.
	old, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	complete, err := s.preparePass(ctx, root, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	scanCtx, cancel := context.WithCancel(ctx)
	control := &scanControl{store: s, rootID: root.ID, complete: complete}
	completedChild, childReads := "", 0
	control.begin = func(p string) (context.Context, func(int, int), func()) {
		if p != path {
			childReads++
			if childReads == 1 {
				completedChild = p
			} else {
				cancel()
			}
		}
		return scanCtx, func(int, int) {}, func() {}
	}
	_, err = scan(context.WithValue(scanCtx, scanControlKey{}, control), path, old, nil, "", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption: %v", err)
	}
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, _, err = openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	_, completed, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if !completed[path] || !completed[completedChild] {
		t.Fatalf("lost frontier: %v", completed)
	}
	visited := []string{}
	result, err := storedScan(t, s, root, nil, true, func(p string) (context.Context, func(int, int), func()) {
		visited = append(visited, p)
		return ctx, func(int, int) {}, func() {}
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range visited {
		if p == path || p == completedChild || hiddenDirectory(p, true) {
			t.Fatalf("completed/excluded directory enumerated: %s", p)
		}
	}
	if len(visited) != 2 {
		t.Fatalf("wrong resumed queue: %v", visited)
	}
	fresh, err := scan(ctx, path, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(treePaths(path, result.Tree), treePaths(path, fresh.Tree)) {
		t.Fatal("resume differs from full scan")
	}
	loaded, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(treePaths(path, loaded), treePaths(path, fresh.Tree)) {
		t.Fatal("committed listings incomplete")
	}
	for _, n := range loaded.Nodes {
		if n.Name == ".private" || n.Name == "secret.txt" {
			t.Fatal("dot directory was persisted")
		}
	}
	if p := allResults(t, testEngine(t, path, loaded), 1, Query{Text: ".keep", Hidden: true}); p.Total != 1 {
		t.Fatal("ordinary dot file lost")
	}
}

func TestDirectoryCommitRollbackAndReconciliation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	for _, name := range []string{"gone/child/old.txt", "keep/a.txt"} {
		writeTestFile(t, filepath.Join(path, name))
	}
	s, _, err := openIndexStore(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := testStoreRoot(t, s, path)
	if _, err = storedScan(t, s, root, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	before, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.beginDirectory(ctx, root.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1100; i++ {
		if err = w.add(ctx, dirItem{Name: fmt.Sprintf("staged-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	during, complete, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if complete[path] || !reflect.DeepEqual(treePaths(path, during), treePaths(path, before)) {
		t.Fatal("staged entries published as a complete directory")
	}
	// Fail after the DELETE inside commit; all published listings must roll back.
	if _, err = s.db.Exec(`CREATE TRIGGER fail_commit BEFORE INSERT ON entries BEGIN SELECT RAISE(ABORT,'injected disk error'); END`); err != nil {
		t.Fatal(err)
	}
	if err = w.commit(ctx, 0, 1100); err == nil {
		t.Fatal("write failure reported success")
	}
	after, complete, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if complete[path] || !reflect.DeepEqual(treePaths(path, after), treePaths(path, before)) {
		t.Fatal("failed transaction damaged previous listings")
	}
	if _, err = s.db.Exec(`DROP TRIGGER fail_commit`); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(path, "gone")); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(path, "keep"), filepath.Join(path, "renamed")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(path, "renamed", "b.txt"))
	if _, err = storedScan(t, s, root, nil, false, nil); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := scan(ctx, path, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(treePaths(path, loaded), treePaths(path, fresh.Tree)) {
		t.Fatalf("removed subtrees survived: %v", treePaths(path, loaded))
	}
	// A changed directory invalidates ancestors and descendants, not siblings.
	writeTestFile(t, filepath.Join(path, "other", "a.txt"))
	if _, err = storedScan(t, s, root, nil, false, nil); err != nil {
		t.Fatal(err)
	}
	var visited []string
	if _, err = storedScan(t, s, root, []string{filepath.Join(path, "renamed")}, false, func(p string) (context.Context, func(int, int), func()) {
		visited = append(visited, p)
		return ctx, func(int, int) {}, func() {}
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range visited {
		if p == filepath.Join(path, "other") {
			t.Fatal("unrelated completed directory reread")
		}
	}
}

func TestEngineRestoresResultsThenReconcilesOfflineChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(path, "old.txt"))
	config, cache := filepath.Join(dir, "roots.json"), filepath.Join(dir, "cache")
	e, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: path}}); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 1, "ready")
	e.Close()
	e.Wait()
	if err = os.Remove(filepath.Join(path, "old.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(path, "new.txt"))
	e, err = New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	waitSearchRoot(t, e, 1, "ready")
	// Before the delayed reconciliation, the restored baseline is searchable.
	if p := allResults(t, e, 1, Query{Text: "old"}); p.Total != 1 {
		t.Fatalf("cache not available before calibration: %+v", p)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var names string
		if err = e.store.db.QueryRow(`SELECT COALESCE(group_concat(name),'') FROM entries WHERE root=?`, e.State().Roots[0].ID).Scan(&names); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(names, "new.txt") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	waitSearchRoot(t, e, 1, "ready")
	if p := allResults(t, e, 2, Query{Text: "new"}); p.Total != 1 {
		t.Fatalf("offline addition not reconciled: %+v", p)
	}
	if p := allResults(t, e, 3, Query{Text: "old"}); p.Total != 0 {
		t.Fatal("offline deletion retained")
	}
}

// Crash the helper without deferred closes, including an uncommitted batch.
func TestStoreCrashRecovery(t *testing.T) {
	if dir := os.Getenv("XFILE_SQLITE_CRASH_TEST"); dir != "" {
		s, _, err := openIndexStore(filepath.Join(dir, "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		root := testStoreRoot(t, s, filepath.Join(dir, "files"))
		if _, err = storedScan(t, s, root, nil, true, nil); err != nil {
			t.Fatal(err)
		}
		w, err := s.beginDirectory(context.Background(), root.ID, root.Path)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 1100; i++ {
			if err = w.add(context.Background(), dirItem{Name: fmt.Sprintf("partial-%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(`DELETE FROM entries WHERE root=?`, root.ID); err != nil {
			t.Fatal(err)
		}
		os.Exit(73)
	}
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "files", "committed.txt"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestStoreCrashRecovery$")
	cmd.Env = append(os.Environ(), "XFILE_SQLITE_CRASH_TEST="+dir)
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("helper did not terminate: %s", output)
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
		t.Fatalf("helper failed: %v %s", err, output)
	}
	s, _, err := openIndexStore(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := Root{ID: rootID(filepath.Join(dir, "files")), Path: filepath.Join(dir, "files")}
	loaded, complete, err := s.load(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if complete[root.Path] || len(loaded.Nodes) != 2 || loaded.Nodes[1].Name != "committed.txt" {
		t.Fatalf("crash published partial listing: %+v %v", loaded.Nodes, complete)
	}
	if _, err = storedScan(t, s, root, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	var staged int
	if err = s.db.QueryRow(`SELECT count(*) FROM staged_entries`).Scan(&staged); err != nil || staged != 0 {
		t.Fatalf("orphan staging retained: %d %v", staged, err)
	}
}

func TestStoredPermissionFailureAndRecovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits do not deny Windows directory access")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	secret := filepath.Join(path, "restricted")
	writeTestFile(t, filepath.Join(secret, "secret.txt"))
	s, _, err := openIndexStore(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := testStoreRoot(t, s, path)
	if _, err = storedScan(t, s, root, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(secret, 0700)
	result, err := storedScan(t, s, root, nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IssueCount != 1 {
		t.Fatalf("denial not recorded: %+v", result)
	}
	loaded, complete, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if complete[secret] || len(loaded.Nodes) != 3 {
		t.Fatal("denial deleted old subtree or marked complete")
	}
	if p := allResults(t, testEngine(t, path, loaded), 1, Query{Text: "secret", Hidden: true}); p.Total != 0 {
		t.Fatal("blocked cached results published")
	}
	if err = os.Chmod(secret, 0700); err != nil {
		t.Fatal(err)
	}
	result, err = storedScan(t, s, root, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p := allResults(t, testEngine(t, path, result.Tree), 1, Query{Text: "secret", Hidden: true}); p.Total != 1 {
		t.Fatal("restored permission still blocked")
	}
}

func TestStoreMigrationPruningIdentityAndCorruption(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(path, "target", "old.txt"))
	writeTestFile(t, filepath.Join(path, "target-copy", "keep.txt"))
	baseline, err := scan(ctx, path, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Legacy-only names prove the engine actually imports the snapshot before
	// calibrating it. Old dot-directory entries must be filtered on import.
	hiddenID := uint32(len(baseline.Tree.Nodes))
	baseline.Tree.Nodes = append(baseline.Tree.Nodes,
		node{Name: ".private", Fold: ".private", Flags: flagDir},
		node{Name: "hidden-old.txt", Fold: "hidden-old.txt", Parent: hiddenID},
		node{Name: "legacy-only.txt", Fold: "legacy-only.txt"})
	cache, config := filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json")
	if err = os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	// Engine roots resolve macOS /var aliases, just as user-saved roots do.
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	root := Root{ID: rootID(resolved), Path: resolved}
	if err = saveSnapshot(ctx, filepath.Join(cache, root.ID+".idx"), baseline.Tree); err != nil {
		t.Fatal(err)
	}
	if err = saveConfig(config, []Root{root}); err != nil {
		t.Fatal(err)
	}
	skips := SkipConfiguration{Paths: []string{}, Overrides: map[string]bool{}}
	for _, rule := range defaultSkipRules([]Root{root}) {
		skips.Overrides[rule.ID] = false
	}
	if err = saveConfig(config+".skips.json", skips); err != nil {
		t.Fatal(err)
	}
	e, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 5, "ready")
	if p := allResults(t, e, 1, Query{Text: "legacy-only"}); p.Total != 1 {
		t.Fatal("legacy snapshot not restored")
	}
	if p := allResults(t, e, 2, Query{Text: "hidden-old", Hidden: true}); p.Total != 0 {
		t.Fatal("legacy dot directory published")
	}
	var complete int
	if err = e.store.db.QueryRow(`SELECT count(*) FROM directories WHERE root=? AND state=2`, root.ID).Scan(&complete); err != nil || complete != 3 {
		t.Fatalf("migration incomplete: %d %v", complete, err)
	}
	if err = e.Rebuild(root.ID); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 4, "ready")
	if err = e.SkipDirectory(filepath.Join(resolved, "target")); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 2, "ready")
	var remaining int
	if err = e.store.db.QueryRow(`SELECT count(*) FROM directories WHERE root=? AND path=?`, root.ID, filepath.Join(resolved, "target")).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("skipped task retained")
	}
	e.Close()
	e.Wait()
	if _, err = os.Stat(filepath.Join(cache, root.ID+".idx")); err != nil {
		t.Fatal("legacy snapshot removed before verification")
	}
	dbPath := filepath.Join(dir, "search", "index.db")
	s, _, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Root object and volume are part of the baseline identity.
	if err = s.prepareRoot(ctx, root, "replacement-volume", 1); err != nil {
		t.Fatal(err)
	}
	loaded, completeMap, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Nodes) != 1 || completeMap[root.Path] {
		t.Fatal("reused a different volume's baseline")
	}
	s.db.Close()
	if err = os.WriteFile(dbPath, []byte("broken sqlite header"), 0600); err != nil {
		t.Fatal(err)
	}
	s, warning, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if warning == "" {
		t.Fatal("corruption silently discarded")
	}
	backups, err := filepath.Glob(dbPath + ".corrupt-*")
	if err != nil || len(backups) == 0 {
		t.Fatal("corrupt database not preserved")
	}
	if data, err := os.ReadFile(backups[0]); err != nil || string(data) != "broken sqlite header" {
		t.Fatal("corrupt database backup differs")
	}
	if _, err = os.Stat(config); err != nil {
		t.Fatal("user root configuration deleted")
	}
}

func TestStoredLargeDirectory(t *testing.T) {
	if os.Getenv("XFILE_SEARCH_BENCH") != "1" {
		t.Skip("set XFILE_SEARCH_BENCH=1 for SQLite million-name validation")
	}
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "files")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "index.db")
	s, _, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := testStoreRoot(t, s, path)
	start := time.Now()
	w, err := s.beginDirectory(ctx, root.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1_000_000; i++ {
		if err = w.add(ctx, dirItem{Name: fmt.Sprintf("文件-%07d.txt", i), Object: uint64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.commit(ctx, 0, 1_000_000); err != nil {
		t.Fatal(err)
	}
	if err = s.finishPass(ctx, root, &tree{}); err != nil {
		t.Fatal(err)
	}
	saveTime := time.Since(start)
	start = time.Now()
	loaded, complete, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Nodes) != 1_000_001 || !complete[path] {
		t.Fatal("large listing lost records")
	}
	loadTime := time.Since(start)
	if _, err = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite million-name directory: save=%s load=%s database=%dMiB", saveTime, loadTime, stat.Size()>>20)
}

func TestStoreReclaimsStagingPages(t *testing.T) {
	ctx := context.Background()
	s, _, err := openIndexStore(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	root := testStoreRoot(t, s, t.TempDir())
	w, err := s.beginDirectory(ctx, root.ID, root.Path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5000; i++ {
		if err = w.add(ctx, dirItem{Name: fmt.Sprintf("record-%d.txt", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.commit(ctx, 0, 5000); err != nil {
		t.Fatal(err)
	}
	var mode, before, after int
	if err = s.db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA freelist_count`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err = s.finishPass(ctx, root, &tree{}); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA freelist_count`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if mode != 2 || after != 0 {
		t.Fatalf("staging pages not reclaimed: mode=%d before=%d after=%d", mode, before, after)
	}
}

func TestIndexWritesDoNotScheduleAnotherScan(t *testing.T) {
	dir := t.TempDir()
	e := &Engine{cache: filepath.Join(dir, "cache"), indexPath: filepath.Join(dir, "search", "index.db")}
	e.skipConfig = SkipConfiguration{Overrides: map[string]bool{}}
	for _, rule := range defaultSkipRules(nil) {
		e.skipConfig.Overrides[rule.ID] = false
	}
	e.updateSkipMatcherLocked(nil)
	r := &rootIndex{dirty: make(chan watchNotice, 10)}
	e.enqueueWatch(r, watchNotice{Paths: []string{filepath.Dir(e.indexPath), filepath.Join(e.cache, "temp"), filepath.Join(dir, ".hidden")}})
	if len(r.dirty) != 0 {
		t.Fatal("index/internal events scheduled a scan")
	}
	wanted := filepath.Join(dir, "documents")
	e.enqueueWatch(r, watchNotice{Paths: []string{filepath.Dir(e.indexPath), wanted}})
	if notice := <-r.dirty; !reflect.DeepEqual(notice.Paths, []string{wanted}) {
		t.Fatalf("unrelated changes filtered: %+v", notice)
	}
	e.enqueueWatch(r, watchNotice{Paths: []string{""}})
	if notice := <-r.dirty; len(notice.Paths) != 1 || notice.Paths[0] != "" {
		t.Fatal("NTFS journal wakeup lost")
	}
	e.enqueueWatch(r, watchNotice{Paths: []string{filepath.Dir(e.indexPath)}, Full: true})
	if notice := <-r.dirty; !notice.Full {
		t.Fatal("coverage loss was filtered")
	}
}

func TestDirectDirectoryChangesRetainUnchangedDescendants(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	s, _, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	path := t.TempDir()
	target := filepath.Join(path, "target")
	writeTestFile(t, filepath.Join(target, "unchanged", "keep.txt"))
	writeTestFile(t, filepath.Join(path, "sibling", "keep.txt"))
	root := testStoreRoot(t, s, path)
	if _, err = storedScan(t, s, root, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(target, "added.txt"))
	writeTestFile(t, filepath.Join(target, "new", "deep", "new.txt"))
	old, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	complete, err := s.prepareChanges(ctx, root, nil, []string{target}, false)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := s.hasPending(ctx, root.ID); err != nil || !pending {
		t.Fatalf("durable frontier lost: %v %v", pending, err)
	}
	var visited []string
	control := &scanControl{store: s, rootID: root.ID, complete: complete, begin: func(p string) (context.Context, func(int, int), func()) {
		visited = append(visited, p)
		return ctx, func(int, int) {}, func() {}
	}}
	result, err := scan(context.WithValue(ctx, scanControlKey{}, control), path, old, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range visited {
		if p == filepath.Join(target, "unchanged") || within(filepath.Join(path, "sibling"), p) {
			t.Fatalf("unchanged subtree reread: %s", p)
		}
	}
	paths := treePaths(path, result.Tree)
	if !slices.Contains(paths, filepath.Join(target, "added.txt")) || !slices.Contains(paths, filepath.Join(target, "new", "deep", "new.txt")) {
		t.Fatalf("new items lost: %v", paths)
	}
	// A move invalidates the old listing and discovers the new subtree despite
	// keeping its object ID; cancellation before finish cannot advance history.
	result.Tree.Checkpoint = 100
	result.Tree.WatchID = "source"
	if err = s.finishPass(ctx, root, result.Tree); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(target, "unchanged"), filepath.Join(target, "moved")); err != nil {
		t.Fatal(err)
	}
	complete, err = s.prepareChanges(ctx, root, nil, []string{target}, false)
	if err != nil {
		t.Fatal(err)
	}
	control.complete = complete
	next, err := scan(context.WithValue(ctx, scanControlKey{}, control), path, result.Tree, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	paths = treePaths(path, next.Tree)
	if slices.Contains(paths, filepath.Join(target, "unchanged", "keep.txt")) || !slices.Contains(paths, filepath.Join(target, "moved", "keep.txt")) {
		t.Fatalf("move lost: %v", paths)
	}
	loaded, _, err := s.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Checkpoint != 100 || loaded.WatchID != "source" {
		t.Fatalf("uncommitted scan advanced source: %+v", loaded)
	}
	// Reopening preserves the source with the directory data.
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := openIndexStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	loaded, _, err = reopened.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Checkpoint != 100 || loaded.WatchID != "source" {
		t.Fatal("source changed on reopen")
	}
	batch, err := reopened.calibrationPaths(ctx, root.ID, "", 2)
	if err != nil || len(batch) != 2 {
		t.Fatalf("batch: %v %v", batch, err)
	}
	after, err := reopened.calibrationPaths(ctx, root.ID, batch[1], 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range after {
		if p <= batch[1] {
			t.Fatal("calibration cursor did not advance")
		}
	}
}

func TestStoreEventIdentityMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	store, _, err := openIndexStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rootPath := t.TempDir()
	writeTestFile(t, filepath.Join(rootPath, "keep.txt"))
	root := testStoreRoot(t, store, rootPath)
	result, err := storedScan(t, store, root, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	result.Tree.Checkpoint = 17
	if err = store.finishPass(ctx, root, result.Tree); err != nil {
		t.Fatal(err)
	}
	// Reproduce the prior on-disk schema, then open it through production migration.
	if _, err = store.db.Exec(`ALTER TABLE roots DROP COLUMN watch_id; PRAGMA user_version=1;`); err != nil {
		t.Fatal(err)
	}
	if err = store.db.Close(); err != nil {
		t.Fatal(err)
	}
	store, _, err = openIndexStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	loaded, complete, err := store.load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Checkpoint != 17 || loaded.WatchID != "" || len(loaded.Nodes) != 2 || !complete[rootPath] {
		t.Fatalf("migration lost baseline: %+v %v", loaded, complete)
	}
	var version int
	if err = store.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("migration version: %d %v", version, err)
	}
}
