package search

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
}
func testEngine(t *testing.T, root string, data *tree) *Engine {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{ctx: ctx, cancel: cancel, generation: 1, owners: map[string]*ownerState{}, signals: make(chan struct{}, 1), roots: []*rootIndex{{Root: Root{ID: "root", Path: root}, data: data, status: "ready", available: true}}}
	t.Cleanup(e.Close)
	return e
}
func allResults(t *testing.T, e *Engine, request uint64, q Query) Page {
	t.Helper()
	id, err := e.Start("test", request, q)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		p, err := e.Page("test", id, "", 200)
		if err != nil {
			t.Fatal(err)
		}
		if p.Complete || p.Error != "" {
			return p
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("search timed out")
	return Page{}
}

func TestScanQueryAndLocalReconciliation(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"业务/合同 报告.TXT", "业务/需求.md", "业务/子目录/a.txt", ".private/合同.txt", "other/报告.txt", "业务相邻/合同.txt", "Cafe\u0301.txt"} {
		writeTestFile(t, filepath.Join(root, name))
	}
	if err := os.Link(filepath.Join(root, "other/报告.txt"), filepath.Join(root, "业务/硬链接.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "业务"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	result, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, root, result.Tree)
	for i, check := range []struct {
		q     Query
		names []string
	}{
		{Query{Text: "合同 报告", Extensions: "txt"}, []string{"合同 报告.TXT"}},
		{Query{Text: "合同", Directory: filepath.Join(root, "业务")}, []string{"合同 报告.TXT"}},
		{Query{Text: "CAFÉ"}, []string{"Cafe\u0301.txt"}},
		{Query{Text: "合同", Hidden: true}, []string{"合同 报告.TXT", "合同.txt"}},
		{Query{Text: "子目录", Kind: "directory"}, []string{"子目录"}},
		{Query{Text: "报告", Extensions: ".txt"}, []string{"合同 报告.TXT", "报告.txt"}},
		{Query{Text: "linked", Kind: "link"}, []string{"linked"}},
		{Query{Text: "txt", Kind: "file"}, []string{"Cafe\u0301.txt", "a.txt", "合同 报告.TXT", "合同.txt", "报告.txt", "硬链接.txt"}},
	} {
		p := allResults(t, e, uint64(i+1), check.q)
		got := []string{}
		for _, h := range p.Items {
			got = append(got, h.Name)
		}
		sort.Strings(got)
		sort.Strings(check.names)
		if !reflect.DeepEqual(got, check.names) {
			t.Fatalf("%+v: got %q want %q", check.q, got, check.names)
		}
	}
	if err = os.Rename(filepath.Join(root, "业务/子目录"), filepath.Join(root, "业务/新目录")); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(root, "other/报告.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "other/new.txt"))
	next, err := scan(context.Background(), root, result.Tree, []string{filepath.Join(root, "业务"), filepath.Join(root, "other")}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := func(tr *tree) []string {
		out := []string{}
		for i := 1; i < len(tr.Nodes); i++ {
			out = append(out, tr.path(root, uint32(i)))
		}
		sort.Strings(out)
		return out
	}
	if !reflect.DeepEqual(paths(next.Tree), paths(want.Tree)) {
		t.Fatalf("incremental scan differs from full scan\ngot %v\nwant %v", paths(next.Tree), paths(want.Tree))
	}
}

func TestSearchSessionsAndSnapshotRecovery(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 450; i++ {
		writeTestFile(t, filepath.Join(root, fmt.Sprintf("item-%03d.txt", i)))
	}
	result, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, root, result.Tree)
	p := allResults(t, e, 1, Query{Text: "item"})
	if len(p.Items) != 200 || p.Total != 450 || p.Cursor == "" {
		t.Fatalf("unbounded or wrong page: %d %+v", len(p.Items), p)
	}
	p2, err := e.Page("test", p.Session, p.Cursor, 2000)
	if err != nil || len(p2.Items) != 250 || p2.Items[0].Name != "item-200.txt" {
		t.Fatalf("second page: %+v %v", p2, err)
	}
	if _, err = e.Page("another-owner", p.Session, "", 200); err == nil {
		t.Fatal("cross-owner page accepted")
	}
	if _, err = e.Resolve("test", p.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.generation++
	e.mu.Unlock()
	if stable, err := e.Page("test", p.Session, p.Cursor, 2000); err != nil || stable.Generation != p.Generation || !reflect.DeepEqual(stable.Items, p2.Items) {
		t.Fatalf("index update changed snapshot: %+v %v", stable, err)
	}
	if _, err = e.Resolve("test", p.Items[0].ID); err != nil {
		t.Fatalf("index update blocked result action: %v", err)
	}
	e.Cancel("early", 9)
	if _, err = e.Start("early", 9, Query{Text: "item"}); err == nil {
		t.Fatal("early cancellation revived")
	}
	e.CloseOwner("early")
	e.Cancel("test", 3)
	if _, err = e.Start("test", 2, Query{Text: "item"}); err == nil {
		t.Fatal("stale request revived")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = scan(ctx, root, nil, nil, "", nil); err == nil {
		t.Fatal("scan ignored cancellation")
	}
	path := filepath.Join(t.TempDir(), "names.idx")
	result.Tree.Checkpoint = 123
	if err = saveSnapshot(context.Background(), path, result.Tree); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSnapshot(context.Background(), path, result.Tree.Volume)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Checkpoint != 123 || !reflect.DeepEqual(loaded.Nodes, result.Tree.Nodes) {
		t.Fatal("snapshot lost records/checkpoint")
	}
	if _, err = loadSnapshot(context.Background(), path, "another-volume"); err == nil {
		t.Fatal("wrong-volume cache accepted")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-9] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadSnapshot(context.Background(), path, result.Tree.Volume); err == nil {
		t.Fatal("corrupt cache accepted")
	}
	if err = saveSnapshot(ctx, path, result.Tree); err == nil {
		t.Fatal("cancelled snapshot replaced existing cache")
	}
	if _, err = validateRoots([]Root{{Path: root}, {Path: filepath.Join(root, ".")}}); err == nil {
		t.Fatal("overlapping roots accepted")
	}
}

func TestSearchSnapshotSurvivesPublishedIndexAndRootRemoval(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"item-keep.txt", "item-deleted.txt"} {
		writeTestFile(t, filepath.Join(root, name))
	}
	baseline, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, root, baseline.Tree)
	id, err := e.Start("test", 1, Query{Text: "item"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(root, "item-deleted.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "item-new.txt"))
	updated, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.roots[0].data = updated.Tree
	e.generation++
	e.mu.Unlock()
	var old Page
	deadline := time.Now().Add(5 * time.Second)
	for {
		old, err = e.Page("test", id, "", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if old.Complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("snapshot search did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	if old.Total != 2 || old.Items[0].Name != "item-deleted.txt" || old.Items[1].Name != "item-keep.txt" {
		t.Fatalf("search mixed published index into snapshot: %+v", old)
	}
	for _, item := range old.Items {
		hit, err := e.Resolve("test", item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = VerifyHit(hit); (err == nil) != (item.Name == "item-keep.txt") {
			t.Fatalf("actual file validation for %s: %v", item.Name, err)
		}
	}
	latest := allResults(t, e, 2, Query{Text: "item"})
	if latest.Total != 2 || latest.Items[0].Name != "item-keep.txt" || latest.Items[1].Name != "item-new.txt" {
		t.Fatalf("new search did not use latest index: %+v", latest)
	}
	if _, err = e.Page("test", old.Session, "", 1000); err == nil {
		t.Fatal("previous search session accepted")
	}
	if _, err = e.Resolve("test", old.Items[1].ID); err == nil {
		t.Fatal("previous search result accepted")
	}
	// Even two queries of the same index generation have separate result IDs.
	current := allResults(t, e, 3, Query{Text: "item"})
	if _, err = e.Resolve("test", latest.Items[0].ID); err == nil {
		t.Fatal("result from a superseded query of the same generation accepted")
	}
	if _, err = e.Resolve("another-owner", current.Items[0].ID); err == nil {
		t.Fatal("cross-owner result accepted")
	}
	e.config = filepath.Join(t.TempDir(), "roots.json")
	e.mu.Lock()
	e.roots[0].cancel = func() {}
	e.mu.Unlock()
	if err = e.Configure([]Root{}); err != nil {
		t.Fatal(err)
	}
	if stable, err := e.Page("test", current.Session, "", 1000); err != nil || !reflect.DeepEqual(stable, current) {
		t.Fatalf("root removal invalidated snapshot: %+v %v", stable, err)
	}
	if hit, err := e.Resolve("test", current.Items[0].ID); err != nil || VerifyHit(hit) != nil {
		t.Fatalf("root removal blocked actual file: %+v %v", hit, err)
	}
	e.CloseOwner("test")
	if _, err = e.Page("test", current.Session, "", 1000); err == nil {
		t.Fatal("closed window retained snapshot")
	}
}

func TestSearchSnapshotRemainsUsableWhileIdle(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "item.txt"))
	baseline, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Use the real engine notification timer, which previously expired sessions.
	dir := t.TempDir()
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	e.mu.Lock()
	e.roots = []*rootIndex{{Root: Root{ID: "root", Path: root}, data: baseline.Tree, status: "ready", available: true}}
	e.mu.Unlock()
	page := allResults(t, e, 1, Query{Text: "item"})
	time.Sleep(31 * time.Second)
	if hit, err := e.Resolve("test", page.Items[0].ID); err != nil || VerifyHit(hit) != nil {
		t.Fatalf("idle session lost result action: %+v %v", hit, err)
	}
	if stable, err := e.Page("test", page.Session, "", 200); err != nil || !reflect.DeepEqual(stable, page) {
		t.Fatalf("idle session lost pagination: %+v %v", stable, err)
	}
}

func TestEngineLifecycle(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(root, "initial.txt"))
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "config.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: root}}); err != nil {
		t.Fatal(err)
	}
	ready := func(count int) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			state := e.State()
			if len(state.Roots) == 1 && (state.Roots[0].Status == "ready" || state.Roots[0].Status == "partial" && state.Roots[0].IssueCount == 0 && state.Roots[0].Error != "") && state.Roots[0].Count == count {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("index not ready: %+v", e.State())
	}
	ready(1)
	writeTestFile(t, filepath.Join(root, "new.txt"))
	e.Hint()
	ready(2)
	if err = e.Configure([]Root{}); err != nil {
		t.Fatal(err)
	}
	if len(e.State().Roots) != 0 {
		t.Fatal("removed root retained")
	}
	if p := allResults(t, e, 1, Query{Text: "txt"}); p.Total != 0 {
		t.Fatal("removed root still searchable")
	}
}

func TestMillionNameIndex(t *testing.T) {
	if os.Getenv("XFILE_SEARCH_BENCH") != "1" {
		t.Skip("set XFILE_SEARCH_BENCH=1 for the million-name performance prototype")
	}
	tr := &tree{Volume: "synthetic", Nodes: make([]node, 1, 1_002_000)}
	tr.Nodes[0] = node{Name: "synthetic", Fold: "synthetic", Flags: flagDir}
	leaves := []uint32{}
	var buildDirs func(uint32, int)
	buildDirs = func(parent uint32, depth int) {
		for i := 0; i < 10; i++ {
			name := fmt.Sprintf("范围-%d", i)
			id := uint32(len(tr.Nodes))
			tr.Nodes = append(tr.Nodes, node{Name: name, Fold: name, Parent: parent, Flags: flagDir})
			if depth == 1 {
				leaves = append(leaves, id)
			} else {
				buildDirs(id, depth-1)
			}
		}
	}
	buildDirs(0, 3)
	for i := 0; i < 1_000_000; i++ {
		name := fmt.Sprintf("file-%07d-report.txt", i)
		switch i % 5 {
		case 1:
			name = fmt.Sprintf("合同 报告-%07d.TXT", i)
		case 2:
			name = fmt.Sprintf("项目方案-%07d.md", i)
		case 3:
			name = fmt.Sprintf("Cafe\u0301-%07d.txt", i)
		case 4:
			name = fmt.Sprintf("long file name with multiple words-%07d.pdf", i)
		}
		tr.Nodes = append(tr.Nodes, node{Name: name, Fold: folded(name), Parent: leaves[(i/1000)%len(leaves)]})
	}
	if err := sortTree(context.Background(), tr); err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, "/synthetic", tr)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	queries := []Query{{Text: "file"}, {Text: "合同"}, {Text: "合"}, {Text: "f"}, {Text: "报告", Extensions: "txt"}, {Text: "不存在"}, {Text: "file-000"}, {Text: "long multiple"}, {Text: "方案"}, {Text: "CAFÉ"}, {Text: "报告", Directory: "/synthetic/范围-0/范围-0/范围-0"}, {Text: "txt", Kind: "file"}, {Text: "范围", Kind: "directory"}}
	times, first := make([]time.Duration, 0, 200), make([]time.Duration, 0, 26)
	views := []rootView{{ID: "root", Path: "/synthetic", Tree: tr}}
	// Core measurements exclude bridge/page construction, as specified by the
	// budget. First-page measurements below use the public asynchronous API.
	for i := 0; i < 201; i++ {
		q := queries[i%len(queries)]
		ss := &session{views: views}
		started := time.Now()
		e.runSearch(context.Background(), ss, q)
		if i > 0 {
			times = append(times, time.Since(started))
		}
		if q.Text == "不存在" && len(ss.refs) != 0 {
			t.Fatal("incorrect count")
		}
	}
	for i := 0; i < 26; i++ {
		started := time.Now()
		id, err := e.Start("test", uint64(i+1), queries[i%len(queries)])
		if err != nil {
			t.Fatal(err)
		}
		for {
			p, err := e.Page("test", id, "", 200)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Items) > 0 || p.Complete {
				first = append(first, time.Since(started))
				break
			}
			time.Sleep(time.Millisecond)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	sort.Slice(first, func(i, j int) bool { return first[i] < first[j] })
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	// Measure actual worker exit on cancellation, beyond just accepting Cancel.
	cancels := []time.Duration{}
	for i := 0; i < 20; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		ss := &session{views: []rootView{{ID: "root", Path: "/synthetic", Tree: tr}}}
		go func() { e.runSearch(ctx, ss, Query{Text: "不存在"}); close(done) }()
		time.Sleep(time.Millisecond)
		started := time.Now()
		cancel()
		<-done
		cancels = append(cancels, time.Since(started))
	}
	sort.Slice(cancels, func(i, j int) bool { return cancels[i] < cancels[j] })
	path := filepath.Join(t.TempDir(), "million.idx")
	started := time.Now()
	if err := saveSnapshot(context.Background(), path, tr); err != nil {
		t.Fatal(err)
	}
	save := time.Since(started)
	stat, _ := os.Stat(path)
	started = time.Now()
	loaded, err := loadSnapshot(context.Background(), path, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	load := time.Since(started)
	var peak runtime.MemStats
	runtime.ReadMemStats(&peak)
	runtime.KeepAlive(loaded)
	t.Logf("million mixed names: queries=200 complete p50=%s p95=%s p99=%s first-page p95=%s cancel p95=%s heap_before=%dMiB heap_after=%dMiB heap_during_load=%dMiB snapshot=%dMiB save=%s load=%s records=%d", times[100], times[190], times[198], first[24], cancels[19], before.HeapAlloc>>20, after.HeapAlloc>>20, peak.HeapAlloc>>20, stat.Size()>>20, save, load, len(loaded.Nodes)-1)
}

func TestCorruptConfigurationCanBeReplaced(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "roots.json")
	if err := os.WriteFile(config, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	e, err := New(filepath.Join(dir, "cache"), config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	if e.State().ConfigError == "" {
		t.Fatal("corrupt configuration was hidden")
	}
	if err = e.Configure([]Root{}); err != nil {
		t.Fatal(err)
	}
	if e.State().ConfigError != "" {
		t.Fatal("configuration error did not clear")
	}
}

func TestVerifiedActionsRejectReplacedFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "item.txt")
	writeTestFile(t, path)
	result, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, root, result.Tree)
	p := allResults(t, e, 1, Query{Text: "item"})
	hit, err := e.Resolve("test", p.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = VerifyHit(hit); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path)
	if err = VerifyHit(hit); err == nil {
		t.Fatal("replaced file accepted")
	}
	hit.Volume = "different-volume"
	if err = VerifyHit(hit); err == nil {
		t.Fatal("changed volume accepted")
	}
	e.CloseOwner("test")
	if _, err = e.Resolve("test", p.Items[0].ID); err == nil {
		t.Fatal("closed window retained actions")
	}
}

func TestSnapshotRejectsInvalidStructure(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "file.txt"))
	result, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "index")
	if err = saveSnapshot(context.Background(), path, result.Tree); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	countOffset := len(snapshotVersion) + 4 + len(result.Tree.Volume) + 16
	nodeOffset := countOffset + 8
	for _, change := range []func([]byte){
		func(b []byte) { b[0] = '?' },
		func(b []byte) { binary.LittleEndian.PutUint64(b[countOffset:], maxNodes+1) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[nodeOffset:], 99) },
		func(b []byte) { b[nodeOffset+12] = 0 },
		func(b []byte) { binary.LittleEndian.PutUint32(b[nodeOffset+13:], 1<<21) },
	} {
		b := append([]byte{}, original...)
		change(b)
		binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = loadSnapshot(context.Background(), path, result.Tree.Volume); err == nil {
			t.Fatal("invalid structure with valid checksum accepted")
		}
	}
}

func TestEventQueueCompactsWithoutLosingCoverage(t *testing.T) {
	r := &rootIndex{dirty: make(chan watchNotice, 4)}
	for i := 0; i < 2048; i++ {
		r.enqueue(watchNotice{Direct: []string{fmt.Sprintf("directory/%d", i%1024)}, Checkpoint: uint64(i + 1)})
	}
	merged := watchNotice{}
	for len(r.dirty) > 0 {
		merged = mergeNotices(merged, <-r.dirty)
	}
	if merged.Full || len(merged.Direct) != 1024 || merged.Checkpoint != 2048 {
		t.Fatalf("ordinary burst became full or lost events: %+v", merged)
	}
	r.enqueue(watchNotice{Direct: []string{"directory"}})
	r.enqueue(watchNotice{Full: true, Checkpoint: 4096})
	r.enqueue(watchNotice{Direct: []string{"other"}})
	merged = <-r.dirty
	if !merged.Full || merged.Checkpoint != 4096 {
		t.Fatal("coverage loss marker discarded")
	}
	paths := make([]string, maxPendingPaths+1)
	for i := range paths {
		paths[i] = fmt.Sprint(i)
	}
	r.enqueue(watchNotice{Direct: paths})
	if !(<-r.dirty).Full {
		t.Fatal("capacity loss must recover coverage")
	}
}
