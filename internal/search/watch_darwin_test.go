//go:build darwin && cgo

package search

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeFSEventsAndBulkDirectory(t *testing.T) {
	dir, err := os.MkdirTemp(".", "fsevents-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	root, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan watchNotice, 64)
	mode, err := watchRoot(ctx, root, nil, func(n watchNotice) {
		select {
		case events <- n:
		default:
		}
	})
	if err != nil {
		t.Skipf("系统未允许启动原生事件流：%v", err)
	}
	if mode.Mode != "fsevents" {
		t.Fatalf("native watch: %+v", mode)
	}
	// The stream is started synchronously. Changes below a newly-created child
	// must cause a root/subtree reconciliation without the application's Hint.
	file := filepath.Join(root, "子目录", "原生事件.txt")
	writeTestFile(t, file)
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("FSEvents did not observe file creation")
		case n := <-events:
			t.Logf("native event: %+v", n)
			if n.Checkpoint == 0 {
				continue
			}
			affected := n.Full
			for _, p := range append(n.Paths, n.Direct...) {
				if within(p, file) {
					affected = true
				}
			}
			if !affected {
				continue
			}
			result, err := scan(ctx, root, nil, nil, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, node := range result.Tree.Nodes {
				if node.Name == "原生事件.txt" {
					found = true
					if node.Object == 0 {
						t.Fatal("bulk reader lost inode")
					}
				}
			}
			if !found {
				t.Fatal("bulk reader lost file")
			}
			cancel()
			return
		}
	}
}

func TestDeniedDirectoryRetainsPrivateBaseline(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	root := t.TempDir()
	secret := filepath.Join(root, "restricted")
	writeTestFile(t, filepath.Join(secret, "secret.txt"))
	initial, err := scan(context.Background(), root, nil, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(secret, 0700)
	next, err := scan(context.Background(), root, initial.Tree, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.IssueCount != 1 || len(next.Tree.Nodes) != len(initial.Tree.Nodes) {
		t.Fatalf("denial discarded baseline: %+v", next)
	}
	e := testEngine(t, root, next.Tree)
	if p := allResults(t, e, 1, Query{Text: "secret", Hidden: true}); p.Total != 0 {
		t.Fatal("inaccessible name published")
	}
	// An unrelated incremental update must retain both the blocked subtree and
	// the incomplete-coverage status until it is actually revalidated.
	other := filepath.Join(root, "other")
	writeTestFile(t, filepath.Join(other, "ok.txt"))
	next, err = scan(context.Background(), root, next.Tree, []string{other}, "", nil)
	if err != nil || next.IssueCount != 1 {
		t.Fatalf("partial coverage was lost: %v %+v", err, next)
	}
	if err = os.Chmod(secret, 0700); err != nil {
		t.Fatal(err)
	}
	next, err = scan(context.Background(), root, next.Tree, []string{secret}, "", nil)
	if err != nil || next.IssueCount != 0 {
		t.Fatalf("permission recovery failed %v", err)
	}
}

func TestFSEventsPersistsHistoryAcrossOfflineChanges(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "sub", "keep.txt"))
	ctx, cancel := context.WithCancel(context.Background())
	notices := make(chan watchNotice, 128)
	state, err := watchRoot(ctx, root, nil, func(n watchNotice) {
		select {
		case notices <- n:
		default:
		}
	})
	if err != nil {
		cancel()
		t.Skipf("系统未允许启动原生事件流：%v", err)
	}
	if state.Identity == "" || state.Checkpoint == 0 {
		cancel()
		t.Skip("volume does not retain FSEvents history")
	}
	old := &tree{WatchID: state.Identity, Checkpoint: state.Checkpoint}
	cancel()
	<-state.Stopped
	writeTestFile(t, filepath.Join(root, "sub", "offline.txt"))
	// Let the system persist this history; no XFile watcher is active.
	time.Sleep(1200 * time.Millisecond)
	for len(notices) > 0 {
		<-notices
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	resumed, err := watchRoot(ctx, root, old, func(n watchNotice) {
		select {
		case notices <- n:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !resumed.Resumed || resumed.Checkpoint != old.Checkpoint {
		t.Fatalf("history not resumed: %+v", resumed)
	}
	timeout := time.NewTimer(8 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case n := <-notices:
			for _, p := range append(n.Paths, n.Direct...) {
				if n.Checkpoint > old.Checkpoint && within(p, filepath.Join(root, "sub", "offline.txt")) {
					return
				}
			}
		case <-timeout.C:
			t.Fatal("offline history was lost")
		}
	}
}

func TestFSEventsFileScopeAndChangedIdentity(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "sub", "file.txt")
	n := darwinNotice(root, p, 42, 0x10000|0x1000)
	if len(n.Paths) != 0 || len(n.Direct) != 1 || n.Direct[0] != filepath.Dir(p) || len(n.Files) != 1 || n.Files[0] != p {
		t.Fatalf("file event recurses: %+v", n)
	}
	if created := darwinNotice(root, p, 42, 0x10000|0x100|0x1000); len(created.Files) != 0 || len(created.Direct) != 1 {
		t.Fatal("delayed creation must use listing differences")
	}
	n = darwinNotice(root, filepath.Dir(p), 43, 0x20000|0x4000)
	if len(n.Paths) != 1 || n.Paths[0] != filepath.Dir(p) {
		t.Fatal("directory security must recurse")
	}
	n = darwinNotice(root, root, 44, 1)
	if len(n.Paths) != 1 || n.Paths[0] != root {
		t.Fatal("coalesced history must recurse")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state, err := watchRoot(ctx, root, &tree{WatchID: "wrong-source", Checkpoint: 42}, func(watchNotice) {})
	if err != nil {
		t.Skipf("系统未允许启动原生事件流：%v", err)
	}
	if state.Resumed {
		t.Fatal("different event database was reused")
	}
}

func TestEngineFSEventsPublishesIndexedFiles(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(root, "baseline.txt"))
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: root}}); err != nil {
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 1, "ready")
	state := e.State()
	if state.Roots[0].Mode != "fsevents" {
		t.Skip("FSEvents not available")
	}
	root = state.Roots[0].Path
	if len(e.TaskState().Files) != 0 {
		t.Fatal("initial baseline flooded task records")
	}
	path := filepath.Join(root, "new.txt")
	writeTestFile(t, path)
	// No Hint/Refresh/enqueue: the actual native stream supplies the file event.
	defer func() {
		if t.Failed() {
			t.Logf("native file records: %+v; batches: %+v", e.TaskState().Files, e.TaskState().History)
		}
	}()
	waitScanState(t, e, func(State) bool {
		files := e.TaskState().Files
		return len(files) == 1 && files[0].Path == path
	})
	modified := filepath.Join(root, "baseline.txt")
	writeTestFile(t, modified)
	waitScanState(t, e, func(State) bool {
		files := e.TaskState().Files
		return len(files) == 2 && files[1].Path == modified
	})
}

func TestEngineFSEventsResumeAvoidsStartupFullScan(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	writeTestFile(t, filepath.Join(root, "target", "stable", "keep.txt"))
	writeTestFile(t, filepath.Join(root, "sibling", "keep.txt"))
	probeCtx, probeCancel := context.WithCancel(context.Background())
	probe, probeErr := watchRoot(probeCtx, root, nil, func(watchNotice) {})
	probeCancel()
	if probeErr != nil {
		t.Skipf("系统未允许启动原生事件流：%v", probeErr)
	}
	<-probe.Stopped
	cache, config := filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json")
	e, err := New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := e
	t.Cleanup(func() { first.Close(); first.Wait() })
	disablePresets(t, e)
	if err = e.Configure([]Root{{Path: root}}); err != nil {
		e.Close()
		e.Wait()
		t.Fatal(err)
	}
	waitSearchRoot(t, e, 5, "ready")
	if e.State().Roots[0].Mode != "fsevents" {
		e.Close()
		e.Wait()
		t.Skip("FSEvents not available")
	}
	// Drain the events overlapping the initial baseline before restarting.
	time.Sleep(1800 * time.Millisecond)
	waitSearchRoot(t, e, 5, "ready")
	e.Close()
	e.Wait()
	e, err = New(cache, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	waitSearchRoot(t, e, 5, "ready")
	time.Sleep(1600 * time.Millisecond)
	if len(e.State().ScanHistory) > 0 {
		t.Fatalf("unchanged restart enumerated directories: %+v", e.State().ScanHistory)
	}
	writeTestFile(t, filepath.Join(root, "target", "added.txt"))
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		state := e.State()
		if state.Roots[0].Status == "ready" && state.Roots[0].Count == 6 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	state := e.State()
	if state.Roots[0].Count != 6 {
		t.Fatalf("native file change not indexed: %+v", state.Roots)
	}
	for _, record := range state.ScanHistory {
		if within(filepath.Join(root, "target", "stable"), record.Path) || within(filepath.Join(root, "sibling"), record.Path) {
			t.Fatalf("file creation reread unchanged descendants: %+v", state.ScanHistory)
		}
	}
	activity := e.TaskState()
	found := false
	for _, batch := range activity.History {
		if batch.Reason == "changes" && batch.Status == "succeeded" && batch.Files > 0 {
			for _, path := range batch.Paths {
				if path == filepath.Join(state.Roots[0].Path, "target") {
					found = true
				}
			}
		}
	}
	if !found || activity.Roots[0].Batch != nil {
		t.Fatalf("native file change missing from completed task activity: %+v", activity)
	}
}
