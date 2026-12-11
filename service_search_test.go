package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"xfile/internal/search"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestSearchBridgeRequiresRegisteredSearchWindow(t *testing.T) {
	s := &FileService{}
	ctx := context.Background()
	checks := []func() error{
		func() error { _, err := s.SearchIndexTask(ctx); return err },
		func() error { _, err := s.SearchIndexState(ctx); return err },
		func() error { return s.SaveSearchRoots(ctx, []search.Root{{Path: t.TempDir()}}) },
		func() error { _, err := s.ChooseSearchDirectory(ctx); return err },
		func() error { _, err := s.StartSearch(ctx, "1", search.Query{Text: "file"}); return err },
		func() error { _, err := s.SearchPage(ctx, "invented", "", 200); return err },
		func() error { return s.CancelSearch(ctx, "1") },
		func() error { return s.RebuildSearchIndex(ctx, "root") },
		func() error { return s.RefreshSearchIndex(ctx) },
		func() error { return s.StopSearchIndex(ctx, "") },
		func() error { return s.ContinueSearchIndex(ctx, "") },
		func() error { return s.SkipSearchDirectory(ctx, "/search") },
		func() error { return s.SaveSearchSkips(ctx, search.SkipConfiguration{}) },
		func() error { _, err := s.SearchResultAction(ctx, "invented", "open"); return err },
		func() error {
			_, err := s.SearchResultPaths(ctx, []SearchSelection{{ID: "invented", Path: "/search/file"}})
			return err
		},
		func() error {
			return s.SearchEntryLocation(ctx, SearchSelection{ID: "invented", Path: "/search/file"}, false)
		},
		func() error { _, err := s.TakeSearchLocation(ctx); return err },
	}
	for i, check := range checks {
		if check() == nil {
			t.Fatalf("unauthenticated bridge call %d accepted", i)
		}
	}
	if s.searchEngine != nil {
		t.Fatal("unauthorized caller started indexing")
	}
}

func TestSearchBatchMetadataAndExpandedSelectionBoundaries(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	folder := filepath.Join(source, "entry-folder")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "entry.txt")
	child := filepath.Join(folder, "nested.txt")
	for _, path := range []string{file, child} {
		if err := os.WriteFile(path, []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(root, filepath.Join(folder, "alias")); err != nil {
		t.Fatal(err)
	}
	e, err := search.New(filepath.Join(root, "cache"), filepath.Join(root, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	overrides := map[string]bool{}
	for _, rule := range e.State().SkipRules {
		overrides[rule.ID] = false
	}
	if err := e.SaveSkips(search.SkipConfiguration{Overrides: overrides}); err != nil {
		t.Fatal(err)
	}
	if err := e.Configure([]search.Root{{Path: source}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		state := e.State()
		if len(state.Roots) == 1 && (state.Roots[0].Status == "ready" || state.Roots[0].Status == "partial") && state.Roots[0].Scanning == nil && state.Roots[0].Count >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index not ready: %+v", state.Roots)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s := &FileService{searchEngine: e, windowIDs: map[string]uint{"feature-search": 1}}
	ctx := context.WithValue(context.Background(), application.WindowKey, targetDirectoryWindow{name: "feature-search"})
	session, err := s.StartSearch(ctx, "1", search.Query{Text: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	var page search.Page
	for {
		page, err = s.SearchPage(ctx, session, "", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if page.Complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("search not complete")
		}
		time.Sleep(time.Millisecond)
	}
	var folderHit search.Hit
	for _, hit := range page.Items {
		if hit.Modified <= 0 {
			t.Fatalf("missing modified time: %+v", hit)
		}
		if hit.Kind == "file" && (hit.Size == nil || *hit.Size != 7) {
			t.Fatalf("missing file size: %+v", hit)
		}
		if hit.Kind == "directory" {
			folderHit = hit
			if hit.Size != nil {
				t.Fatal("uncalculated directory has size")
			}
		}
	}
	if folderHit.ID == "" {
		t.Fatal("missing directory hit")
	}
	if paths, err := s.SearchResultPaths(ctx, []SearchSelection{{ID: folderHit.ID, Path: child}}); err != nil || len(paths) != 1 || paths[0] != child {
		t.Fatalf("valid child rejected: %v %v", paths, err)
	}
	for _, path := range []string{root, file, filepath.Join(folder, "alias", "source", "entry.txt")} {
		if _, err := s.SearchResultPaths(ctx, []SearchSelection{{ID: folderHit.ID, Path: path}}); err == nil {
			t.Fatalf("escaped ancestor accepted: %s", path)
		}
	}
	if err = e.Configure([]search.Root{}); err != nil {
		t.Fatal(err)
	}
	if paths, err := s.SearchResultPaths(ctx, []SearchSelection{{ID: folderHit.ID, Path: child}}); err != nil || len(paths) != 1 || paths[0] != child {
		t.Fatalf("index configuration blocked existing selection: %v %v", paths, err)
	}
	if path, err := s.SearchResultAction(ctx, folderHit.ID, "copy"); err != nil || path != folder {
		t.Fatalf("index configuration blocked copy: %s %v", path, err)
	}
	if err = s.SearchEntryLocation(ctx, SearchSelection{ID: folderHit.ID, Path: child}, false); err != nil {
		t.Fatalf("index configuration blocked locate: %v", err)
	}
	if err = os.Rename(folder, folder+"-previous"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SearchResultAction(ctx, folderHit.ID, "copy"); err == nil {
		t.Fatal("replaced directory accepted after index configuration")
	}
}

func TestSearchTaskReadOnlyMainWindowAndLazyEngine(t *testing.T) {
	s := &FileService{windowIDs: map[string]uint{"main": 1}}
	mainCtx := context.WithValue(context.Background(), application.WindowKey, targetDirectoryWindow{name: "main"})
	if state, err := s.SearchIndexTask(mainCtx); err != nil || len(state.Roots) != 0 || len(state.History) != 0 || s.searchEngine != nil {
		t.Fatalf("task inspection initialized search or failed: %+v %v", state, err)
	}
	if err := s.StopSearchIndex(mainCtx, ""); err != nil || s.searchEngine != nil {
		t.Fatalf("stop initialized absent engine: %v", err)
	}
	if err := s.ContinueSearchIndex(mainCtx, ""); err != nil || s.searchEngine != nil {
		t.Fatalf("continue initialized absent engine: %v", err)
	}
	if err := s.StopSearchIndex(mainCtx, "root"); err == nil {
		t.Fatal("main window accepted per-root control")
	}
	searchCtx := context.WithValue(context.Background(), application.WindowKey, targetDirectoryWindow{name: "feature-search"})
	if _, err := s.SearchIndexTask(searchCtx); err == nil {
		t.Fatal("task bridge accepted another window")
	}
	s.windowIDs["main"] = 2
	if s.StopSearchIndex(mainCtx, "") == nil || s.ContinueSearchIndex(mainCtx, "") == nil {
		t.Fatal("closed main window controlled index")
	}
	if _, err := s.SearchIndexTask(mainCtx); err == nil {
		t.Fatal("task bridge accepted a closed main window")
	}
	s.windowIDs["main"] = 1
	dir := t.TempDir()
	e, err := search.New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close(); e.Wait() }()
	s.searchEngine = e
	if err := s.StopSearchIndex(mainCtx, ""); err != nil || !e.State().Stopped {
		t.Fatalf("registered main window cannot stop index: %v", err)
	}
	s.windowIDs["feature-search"] = 1
	if err := s.ContinueSearchIndex(searchCtx, ""); err != nil || e.State().Stopped {
		t.Fatalf("registered search window cannot continue index: %v", err)
	}
	if state, err := s.SearchIndexTask(mainCtx); err != nil || state.Roots == nil || state.History == nil {
		t.Fatalf("existing engine not readable: %+v %v", state, err)
	}
	if _, err := s.SearchIndexState(mainCtx); err == nil {
		t.Fatal("activity access widened search APIs")
	}
}

func TestSearchNavigationQueueAndShutdown(t *testing.T) {
	s := &FileService{searchLocation: &SearchLocation{Directory: "/example", Select: "/example/file.txt"}}
	if got := s.takeSearchLocation(); got == nil || got.Select != "/example/file.txt" {
		t.Fatalf("lost navigation %+v", got)
	}
	if s.takeSearchLocation() != nil {
		t.Fatal("navigation replayed")
	}
	dir := t.TempDir()
	e, err := search.New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.searchEngine = e
	if err = s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if _, err = e.Start("test", 1, search.Query{Text: "file"}); err == nil {
		t.Fatal("shutdown accepted new work")
	}
}
