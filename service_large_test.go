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

func TestLargeSearchBridge(t *testing.T) {
	ctx := context.Background()
	s := &FileService{windowIDs: map[string]uint{"feature-large": 1, "feature-search": 1}}
	if _, err := s.StartLargeSearch(ctx, "1", "", false); err == nil || s.searchEngine != nil {
		t.Fatal("unregistered window")
	}
	large := context.WithValue(ctx, application.WindowKey, targetDirectoryWindow{name: "feature-large"})
	ordinary := context.WithValue(ctx, application.WindowKey, targetDirectoryWindow{name: "feature-search"})
	if _, err := s.StartLargeSearch(ordinary, "1", "", false); err == nil {
		t.Fatal("ordinary window accepted")
	}
	if _, err := s.SearchIndexState(large); err == nil {
		t.Fatal("large window allowed to change search scope")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "test.txt")
	if err = os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e, err := search.New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.searchEngine = e
	defer s.ServiceShutdown()
	overrides := map[string]bool{}
	for _, rule := range e.State().SkipRules {
		overrides[rule.ID] = false
	}
	if err = e.SaveSkips(search.SkipConfiguration{Overrides: overrides}); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartLargeSearch(large, "1", root, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.LargeSearchPage(ordinary, id, search.LargeFilter{}, 0, 0); err == nil {
		t.Fatal("owner isolation")
	}
	var p search.LargePage
	deadline := time.Now().Add(5 * time.Second)
	for !p.Complete && time.Now().Before(deadline) {
		p, err = s.LargeSearchPage(large, id, search.LargeFilter{}, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if len(p.Items) != 1 || p.Total != 1 || p.Bytes != 3 {
		t.Fatal(p)
	}
	if len(e.State().Roots) != 0 {
		t.Fatal("name index scope changed")
	}
	key := p.Items[0].ID
	if got, err := s.SearchResultAction(large, key, "copy"); err != nil || got != path {
		t.Fatal(got, err)
	}
	if _, err = s.SearchResultPaths(large, []SearchSelection{{ID: key, Path: dir}}); err == nil {
		t.Fatal("forged target")
	}
	if _, err = s.SearchResultPaths(ordinary, []SearchSelection{{ID: key, Path: path}}); err == nil {
		t.Fatal("cross-window path")
	}
	if err = os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SearchResultPaths(large, []SearchSelection{{ID: key, Path: path}}); err == nil {
		t.Fatal("replaced file accepted")
	}
	s.closeSearchOwner("feature-large:1")
	if _, err = s.LargeSearchPage(large, id, search.LargeFilter{}, 0, 0); err == nil {
		t.Fatal("closed window")
	}
}
