package search

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func sizeFixture(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(filepath.Join(dir, "cache"), filepath.Join(dir, "roots.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close(); e.Wait() })
	conf := SkipConfiguration{Overrides: map[string]bool{}}
	for _, rule := range defaultSkipRules(nil) {
		if within(rule.Path, root) {
			conf.Overrides[rule.ID] = false
		}
	}
	if err = e.SaveSkips(conf); err != nil {
		t.Fatal(err)
	}
	return e, root
}
func sizeDone(t *testing.T, e *Engine, id string, f LargeFilter) LargePage {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		p, err := e.LargeResults("test", id, f, 0, 0)
		if err != nil || p.Error != "" {
			t.Fatalf("page %v %s", err, p.Error)
		}
		if p.Complete {
			return p
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("timeout")
	return LargePage{}
}
func TestLargeNative(t *testing.T) {
	e, root := sizeFixture(t)
	big := filepath.Join(root, "子目录", "Movie.MP4")
	writeTestFile(t, big)
	if err := os.Truncate(big, 5<<30); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".hidden"))
	writeTestFile(t, filepath.Join(root, ".cache", "excluded"))
	writeTestFile(t, filepath.Join(root, "a.txt"))
	if err := os.Symlink(big, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	id, err := e.StartLarge("test", 1, []string{root}, false)
	if err != nil {
		t.Fatal(err)
	}
	p := sizeDone(t, e, id, LargeFilter{})
	if p.Total != 2 || p.Issues != 0 || p.Bytes != 5<<30+4 || p.Items[0].Path != big || p.Items[0].Modified <= 0 {
		t.Fatalf("wrong listing: %+v", p)
	}
	hit, err := e.ResolveLarge("test", p.Items[0].ID)
	if err != nil || VerifyHit(hit) != nil {
		t.Fatalf("unverified %v %v", err, VerifyHit(hit))
	}
	info, _ := os.Stat(big)
	if info.ModTime().UnixMilli() != hit.Modified {
		t.Fatal(hit.Modified, info.ModTime().UnixMilli())
	}
	if _, err = e.ResolveLarge("wrong", hit.ID); err == nil {
		t.Fatal("wrong owner accepted")
	}
	if p = sizeDone(t, e, id, LargeFilter{Min: 5 << 30, Max: 5 << 30, Category: "video"}); p.Total != 1 {
		t.Fatal(p)
	}
	if p = sizeDone(t, e, id, LargeFilter{Hidden: true}); p.Total != 3 {
		t.Fatal(p)
	}
	if err = os.Rename(big, big+".old"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, big)
	if VerifyHit(hit) == nil {
		t.Fatal("replacement allowed")
	}
}
func TestLargePagingAndStop(t *testing.T) {
	e, root := sizeFixture(t)
	for i := 0; i < 1003; i++ {
		writeTestFile(t, filepath.Join(root, fmt.Sprintf("%04d", i)))
	}
	id, err := e.StartLarge("test", 1, []string{root}, true)
	if err != nil {
		t.Fatal(err)
	}
	p := sizeDone(t, e, id, LargeFilter{})
	if len(p.Items) != 1000 || p.Total != 1003 {
		t.Fatal(len(p.Items), p.Total, p.Issues)
	}
	next, err := e.LargeResults("test", id, LargeFilter{}, 1000, 0)
	if err != nil || len(next.Items) != 3 || next.Items[0].Name != "1000" {
		t.Fatal(next, err)
	}
	newID, err := e.StartLarge("test", 2, []string{root}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.StopLarge("test", newID); err != nil {
		t.Fatal(err)
	}
	if _, err = e.ResolveLarge("test", p.Items[0].ID); err == nil {
		t.Fatal("expired session accepted")
	}
	if !sizeDone(t, e, newID, LargeFilter{}).Stopped {
		t.Fatal("stop lost")
	}
}
func TestLargeMonitor(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip()
	}
	e, root := sizeFixture(t)
	path := filepath.Join(root, "a.bin")
	writeTestFile(t, path)
	id, err := e.StartLarge("test", 1, []string{root}, false)
	if err != nil {
		t.Fatal(err)
	}
	f := LargeFilter{Min: 100 << 20}
	if p := sizeDone(t, e, id, f); p.Total != 0 {
		t.Fatal(p)
	}
	j := e.large.job
	for _, size := range []int64{200 << 20, 8} {
		if err = os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		limit := time.Now().Add(6 * time.Second)
		for {
			j.mu.Lock()
			d := j.dirs[root]
			ok := d != nil && len(d.blocks) > 0 && d.blocks[0][0].Bytes == size
			j.mu.Unlock()
			if ok {
				break
			}
			if time.Now().After(limit) {
				t.Fatal("size not updated", size)
			}
			time.Sleep(time.Millisecond * 25)
		}
		if sizeDone(t, e, id, f).Total != 0 {
			t.Fatal("snapshot changed")
		}
	}
}
func BenchmarkLargeFilterMillion(b *testing.B) {
	dirs := make([]*sizeDir, 10000)
	for i := range dirs {
		files := make([]sizeFile, 100)
		for k := range files {
			files[k] = sizeFile{Name: fmt.Sprintf("data-%d.zip", k), Bytes: int64(100-k)<<20 + int64(i), Object: uint64(i*100 + k + 1)}
		}
		dirs[i] = &sizeDir{path: fmt.Sprint(i), blocks: [][]sizeFile{files}}
	}
	b.ResetTimer()
	for b.Loop() {
		v := largeView{filter: LargeFilter{Min: 100 << 20}}
		v.collect(dirs)
		v.loadThrough(PageSize)
		if v.total != 10000 || len(v.refs) != PageSize {
			b.Fatal()
		}
	}
}
func TestLargeNoFollow(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(root, filepath.Join(root, "cycle")); err != nil {
		t.Fatal(err)
	}
	job := largeJob{ctx: context.WithValue(context.Background(), sizeScanKey{}, true)}
	if job.read(sizeWork{path: filepath.Join(root, "cycle")}, false).err == nil {
		t.Fatal("followed link")
	}
}

func TestLargePersistentBlocks(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "sizes.db")
	ctx := context.Background()
	j := &largeJob{ctx: ctx, scope: "s", skip: &skipMatcher{}}
	vols := map[string]string{root: "disk"}
	db := j.openCache(path, false, vols)
	if db == nil {
		t.Fatal("missing cache")
	}
	defer db.Close()
	d := &sizeDir{path: root, volume: "disk", blocks: [][]sizeFile{{{Name: "a.mp4", Bytes: 100 << 20, Object: 5}}, {{Name: "small", Bytes: 12}}}}
	if err := j.save(db, map[string]*sizeDir{root: d}, true); err != nil {
		t.Fatal(err)
	}
	check := func(scope string, want bool) {
		t.Helper()
		other := &largeJob{ctx: ctx, scope: scope, skip: &skipMatcher{}}
		cache := other.openCache(path, false, vols)
		if cache == nil {
			t.Fatal("cache not readable")
		}
		cache.Close()
		if (other.preview != nil) != want {
			t.Fatal("stale or missing preview", scope, want)
		}
		if want && (len(other.preview[root].blocks) != 1 || other.preview[root].blocks[0][0].Name != "a.mp4") {
			t.Fatal("wrong range")
		}
	}
	check("s", true)
	check("different", false)
	if err := j.save(db, map[string]*sizeDir{root: nil}, false); err != nil {
		t.Fatal(err)
	}
	check("s", false)
}
func TestLargeWatchChangeAndReuse(t *testing.T) {
	e, root := sizeFixture(t)
	dir := filepath.Join(root, "sub")
	writeTestFile(t, filepath.Join(dir, "old"))
	id, err := e.StartLarge("test", 1, []string{root}, false)
	if err != nil {
		t.Fatal(err)
	}
	if p := sizeDone(t, e, id, LargeFilter{}); p.Total != 1 {
		t.Fatal(p)
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return
	}
	if err = os.Rename(dir, dir+"2"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	job := e.large.job
	for {
		job.mu.Lock()
		ok := job.dirs[dir] == nil && job.dirs[dir+"2"] != nil
		job.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rename not indexed")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if sizeDone(t, e, id, LargeFilter{}).Items[0].Path != filepath.Join(dir, "old") {
		t.Fatal("old snapshot changed")
	}
	e.CloseOwner("test")
	id, err = e.StartLarge("test", 1, []string{root}, false)
	if err != nil {
		t.Fatal(err)
	}
	if e.large.job != job {
		t.Fatal("unexpected rescan")
	}
	if p := sizeDone(t, e, id, LargeFilter{}); p.Total != 1 || p.Items[0].Path != filepath.Join(dir+"2", "old") {
		t.Fatal(p)
	}
}
func BenchmarkLargeNativeScan(b *testing.B) {
	root := b.TempDir()
	for i := 0; i < 200; i++ {
		dir := filepath.Join(root, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			b.Fatal(err)
		}
		for k := 0; k < 100; k++ {
			file := filepath.Join(dir, fmt.Sprintf("%03d.bin", k))
			if err := os.WriteFile(file, nil, 0600); err != nil {
				b.Fatal(err)
			}
			if k == 0 {
				if err := os.Truncate(file, 150<<20); err != nil {
					b.Fatal(err)
				}
			}
		}
	}
	ctx := context.WithValue(context.Background(), sizeScanKey{}, true)
	for b.Loop() {
		j := &largeJob{ctx: ctx, skip: &skipMatcher{}, dirs: map[string]*sizeDir{}}
		if n := j.walk([]sizeWork{{path: root}}, true, nil); n != 0 || j.scanned.Load() != 20200 {
			b.Fatal(n, j.scanned.Load())
		}
	}
}

func BenchmarkLargePageMillion(b *testing.B) {
	job := &largeJob{dirs: map[string]*sizeDir{}, revision: 1, complete: true}
	e := &Engine{large: &largeSession{owner: "test", id: token(), job: job, issued: map[string]Hit{}}}
	for i := 0; i < 10000; i++ {
		files := make([]sizeFile, 100)
		for k := range files {
			files[k] = sizeFile{Name: fmt.Sprintf("文件-%d.mp4", k), Bytes: int64(100-k)<<20 + int64(i), Object: uint64(i*100 + k + 1)}
		}
		path := filepath.Join("data", fmt.Sprintf("目录-%d", i))
		job.dirs[path] = &sizeDir{path: path, blocks: [][]sizeFile{files}}
	}
	for b.Loop() {
		e.large.view = nil
		p, err := e.LargeResults("test", e.large.id, LargeFilter{Min: 100 << 20}, 0, 0)
		if err != nil || p.Total != 10000 || len(p.Items) != 1000 {
			b.Fatal(err, p.Total)
		}
		if _, err = json.Marshal(p); err != nil {
			b.Fatal(err)
		}
	}
}
