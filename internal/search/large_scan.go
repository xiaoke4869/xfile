package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const sizeBlockLen = 512

// A block is a descending size run. SQLite can ignore entire blocks below
// the threshold on reopen without decoding a million path names.
func (j *largeJob) openCache(path string, refresh bool, volumes map[string]string) *sql.DB {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil
	}
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(j.ctx, `PRAGMA busy_timeout=2000; PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS size_blocks(scope TEXT NOT NULL,dir TEXT NOT NULL,volume TEXT NOT NULL,hidden INTEGER NOT NULL,peak INTEGER NOT NULL,files BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS size_peak ON size_blocks(scope,peak DESC);
 CREATE INDEX IF NOT EXISTS size_parent ON size_blocks(scope,dir);`)
	if err != nil {
		db.Close()
		return nil
	}
	_ = os.Chmod(path, 0600)
	if refresh {
		return db
	}
	rows, err := db.QueryContext(j.ctx, "SELECT dir,volume,hidden,files FROM size_blocks WHERE scope=? AND peak>=? ORDER BY peak DESC", j.scope, 100<<20)
	if err != nil {
		return db
	}
	defer rows.Close()
	preview := make(map[string]*sizeDir)
	for rows.Next() {
		var path, volume string
		var hidden bool
		var data []byte
		if rows.Scan(&path, &volume, &hidden, &data) != nil {
			return db
		}
		var valid bool
		for root := range volumes {
			if within(root, path) {
				valid = true
				break
			}
		}
		if !valid || j.skip.matches(path) || hiddenDirectory(path, true) {
			continue
		}
		var files []sizeFile
		if json.Unmarshal(data, &files) != nil || len(files) > sizeBlockLen {
			return db
		}
		for _, f := range files {
			if !validEntryName(f.Name) || f.Bytes < 0 {
				return db
			}
		}
		d := preview[path]
		if d == nil {
			d = &sizeDir{path: path, volume: volume, hidden: hidden}
			preview[path] = d
		}
		d.blocks = append(d.blocks, files)
	}
	if rows.Err() == nil && len(preview) > 0 {
		j.mu.Lock()
		if !j.stopped {
			j.preview = preview
			j.revision++
		}
		j.mu.Unlock()
	}
	return db
}
func (j *largeJob) save(db *sql.DB, changed map[string]*sizeDir, full bool) error {
	tx, err := db.BeginTx(j.ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if full {
		// Retain only the latest selected scope. A cancelled write cannot replace it.
		if _, err = tx.ExecContext(j.ctx, "DELETE FROM size_blocks"); err != nil {
			return err
		}
	}
	put, err := tx.PrepareContext(j.ctx, "INSERT INTO size_blocks VALUES(?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer put.Close()
	for path, d := range changed {
		if !full {
			if _, err = tx.ExecContext(j.ctx, "DELETE FROM size_blocks WHERE scope=? AND dir=?", j.scope, path); err != nil {
				return err
			}
		}
		if d == nil {
			continue
		}
		for _, block := range d.blocks {
			buf, err := json.Marshal(block)
			if err != nil {
				return err
			}
			if _, err = put.ExecContext(j.ctx, j.scope, path, d.volume, d.hidden, block[0].Bytes, buf); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

type sizeWork struct {
	path   string
	hidden bool
}
type sizeRead struct {
	dir      *sizeDir
	children []sizeWork
	err      error
}

func (j *largeJob) read(w sizeWork, progress bool) sizeRead {
	d := &sizeDir{path: w.path, hidden: w.hidden}
	res := sizeRead{dir: d}
	if _, err := checkedDirectory(w.path); err != nil {
		res.err = err
		return res
	}
	if networkPath(w.path) {
		res.err = errors.New("不支持网络位置")
		return res
	}
	d.volume, res.err = volumeID(w.path)
	if res.err != nil {
		return res
	}
	var block []sizeFile
	flush := func() {
		if len(block) == 0 {
			return
		}
		slices.SortFunc(block, sizeOrder)
		// Keep small files out of the warm-start read, even in mixed folders.
		split := 0
		for split < len(block) && block[split].Bytes >= 100<<20 {
			split++
		}
		if split > 0 {
			d.blocks = append(d.blocks, block[:split:split])
		}
		if split < len(block) {
			d.blocks = append(d.blocks, block[split:])
		}
		block = nil
	}
	last := time.Now()
	res.err = readDirectory(j.ctx, w.path, func(item dirItem) error {
		if j.ctx.Err() != nil {
			return j.ctx.Err()
		}
		if progress && j.scanned.Add(1) > maxNodes {
			return errors.New("扫描项目过多，请缩小范围")
		}
		if item.Flags&flagLink != 0 || !validEntryName(item.Name) {
			return nil
		}
		dot := item.Name[0] == '.'
		hidden := item.Flags&flagHidden != 0 || dot
		if item.Flags&flagDir != 0 {
			if dot {
				return nil
			}
			path := filepath.Join(w.path, item.Name)
			if j.skip.matches(path) || slices.Contains(j.roots, path) || runtime.GOOS == "darwin" && path == "/Volumes" {
				// Separately enumerated local volumes are roots of their own.
				return nil
			}
			d.children = append(d.children, path)
			res.children = append(res.children, sizeWork{path, w.hidden || hidden})
			return nil
		}
		if !item.Regular || item.Size < 0 {
			return nil
		}
		block = append(block, sizeFile{item.Name, item.Size, item.Modified, item.Object, hidden})
		if len(block) >= sizeBlockLen || progress && item.Size >= 100<<20 && time.Since(last) > 70*time.Millisecond {
			flush()
			if progress && time.Since(last) > 70*time.Millisecond {
				snapshot := *d
				snapshot.children = nil
				j.publish(&snapshot)
				last = time.Now()
			}
		}
		return nil
	})
	flush()
	return res
}
func (j *largeJob) publish(d *sizeDir) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.stopped {
		return
	}
	j.dirs[d.path] = d
	j.revision++
}

// A single scheduler owns the queue. Workers never block submitting children
// to their own pool, including on very wide directory trees.
func (j *largeJob) walk(queue []sizeWork, progress bool, changed map[string]*sizeDir) int {
	concurrency := min(6, max(2, runtime.GOMAXPROCS(0)))
	jobs := make(chan sizeWork)
	results := make(chan sizeRead, concurrency)
	var group sync.WaitGroup
	for range concurrency {
		group.Go(func() {
			for w := range jobs {
				r := j.read(w, progress)
				select {
				case results <- r:
				case <-j.ctx.Done():
					return
				}
			}
		})
	}
	defer func() { close(jobs); group.Wait() }()
	pending, issues := 0, 0
	for len(queue) > 0 || pending > 0 {
		var send chan sizeWork
		var next sizeWork
		if n := len(queue); n > 0 {
			next = queue[n-1]
			send = jobs
		}
		select {
		case <-j.ctx.Done():
			return issues
		case send <- next:
			queue = queue[:len(queue)-1]
			pending++
		case r := <-results:
			pending--
			// A rename may deliver both a subtree invalidation for the old
			// name and a parent refresh. Never resurrect the vanished path.
			if !progress && os.IsNotExist(r.err) {
				changed[r.dir.path] = nil
				continue
			}
			if r.err != nil {
				issues++
				if j.scanned.Load() > maxNodes {
					j.mu.Lock()
					j.problem = "扫描项目过多，请缩小范围"
					j.mu.Unlock()
					j.cancel()
					return issues
				}
			}
			if progress {
				j.publish(r.dir)
			} else {
				changed[r.dir.path] = r.dir
			}
			queue = append(queue, r.children...)
		}
	}
	return issues
}
func (j *largeJob) run(path string, refresh bool) {
	ctx, cancel := context.WithCancel(j.ctx)
	defer cancel()
	var queue []sizeWork
	volumes := map[string]string{}
	notices := j.notices
	monitored := true
	var identities []string
	issues := 0
	for _, p := range j.roots {
		info, err := checkedDirectory(p)
		if err != nil || j.skip.matches(p) || hiddenDirectory(p, true) {
			issues++
			continue
		}
		actual, err := filepath.EvalSymlinks(p)
		if err != nil || !sameSizePath(p, actual) {
			issues++
			continue
		}
		v, err := volumeID(p)
		if err != nil {
			issues++
			continue
		}
		obj, err := pathObjectID(p, info)
		if err != nil {
			issues++
			continue
		}
		volumes[p] = v
		identities = append(identities, p, v, objectText(obj))
		queue = append(queue, sizeWork{path: p})
		watch, err := watchRoot(ctx, p, nil, notices.enqueue)
		if err != nil || watch.Mode == "scan" {
			monitored = false
		}
	}
	j.scope = rootID(strings.Join(slices.Concat(identities, j.skip.paths), "\x00"))
	db := j.openCache(path, refresh, volumes)
	if db != nil {
		defer db.Close()
	}
	issues += j.walk(queue, true, nil)
	// Results can be paged while persisting. Publish completion with any
	// persistence failure, so the last poll cannot miss an error.
	failed := false
	if ctx.Err() == nil && len(volumes) > 0 {
		failed = db == nil || j.save(db, j.dirs, true) != nil
	}
	j.mu.Lock()
	if j.stopped {
		j.mu.Unlock()
		return
	}
	if failed {
		j.problem = "大小索引保存失败，下次打开需要重新扫描"
	}
	j.identities = identities
	j.complete = true
	j.monitored = monitored && ctx.Err() == nil && len(volumes) > 0
	j.issues = issues
	j.preview = nil
	j.revision++
	if len(volumes) == 0 {
		j.problem = "所选范围不可访问或已被跳过，请检查权限和跳过目录设置"
	}
	j.mu.Unlock()
	if ctx.Err() != nil || len(volumes) == 0 {
		return
	}
	if !monitored {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-notices.dirty:
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			select {
			case extra := <-notices.dirty:
				n = mergeNotices(n, extra)
			default:
			}
			if n.Err != nil {
				j.mu.Lock()
				j.monitored = false
				j.mu.Unlock()
				return
			}
			j.update(n, db)
		}
	}
}
func sameSizePath(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

// Directory objects are replaced, never edited in place. An existing page
// keeps references to its original objects until the next filter or session.
func (j *largeJob) update(n watchNotice, db *sql.DB) {
	changed := map[string]*sizeDir{}
	var queue []sizeWork
	issues := 0
	if n.Full {
		for p := range j.dirs {
			changed[p] = nil
		}
		for _, p := range j.roots {
			if !j.skip.matches(p) && !hiddenDirectory(p, true) {
				queue = append(queue, sizeWork{path: p})
			}
		}
	} else {
		// Coalesced events and subtree permission changes require more
		// than the immediate parent listing.
		for _, path := range n.Paths {
			prev := j.dirs[path]
			if j.skip.matches(path) {
				continue
			}
			if prev == nil {
				if parent := filepath.Dir(path); j.dirs[parent] != nil {
					n.Direct = append(n.Direct, parent)
				}
				continue
			}
			for p := range j.dirs {
				if within(path, p) {
					changed[p] = nil
				}
			}
			queue = append(queue, sizeWork{path, prev.hidden})
		}
		for _, path := range n.Direct {
			if _, ok := changed[path]; ok {
				continue
			}
			old := j.dirs[path]
			if old == nil || j.skip.matches(path) {
				continue
			}
			r := j.read(sizeWork{path, old.hidden}, false)
			if r.err != nil {
				if !os.IsNotExist(r.err) {
					issues++
				}
				changed[path] = nil
			} else {
				changed[path] = r.dir
			}
			current := map[string]bool{}
			for _, child := range r.children {
				current[child.path] = true
				if prev := j.dirs[child.path]; prev == nil || prev.hidden != child.hidden {
					queue = append(queue, child)
				}
			}
			for _, removed := range old.children {
				if current[removed] {
					continue
				}
				for p := range j.dirs {
					if within(removed, p) {
						changed[p] = nil
					}
				}
			}
		}
	}
	if len(changed) == 0 && len(queue) == 0 {
		return
	}
	if len(queue) > 0 {
		issues += j.walk(queue, false, changed)
	}
	if j.ctx.Err() != nil {
		return
	}
	j.mu.Lock()
	for path, d := range changed {
		if d == nil {
			delete(j.dirs, path)
		} else {
			j.dirs[path] = d
		}
	}
	if issues > 0 {
		j.monitored = false
	}
	j.mu.Unlock()
	if db != nil && j.save(db, changed, n.Full) != nil {
		j.mu.Lock()
		j.monitored = false
		j.mu.Unlock()
	}
}
