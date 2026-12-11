package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// The database stores durable directory listings and the traversal frontier.
// Searches still use immutable in-memory trees, with the existing matching rules.
type indexStore struct{ db *sql.DB }

const storeSchema = `
CREATE TABLE IF NOT EXISTS roots (
 id TEXT PRIMARY KEY, path TEXT NOT NULL, volume TEXT NOT NULL,
 object TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 1,
 journal TEXT NOT NULL DEFAULT '0', checkpoint TEXT NOT NULL DEFAULT '0',
 updated INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS directories (
 root TEXT NOT NULL REFERENCES roots(id) ON DELETE CASCADE,
 path TEXT NOT NULL, parent TEXT, name TEXT NOT NULL, object TEXT NOT NULL,
 state INTEGER NOT NULL DEFAULT 0, elapsed INTEGER NOT NULL DEFAULT 0,
 directories INTEGER NOT NULL DEFAULT 0, files INTEGER NOT NULL DEFAULT 0,
 error TEXT NOT NULL DEFAULT '', PRIMARY KEY(root,path)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS directory_parent ON directories(root,parent);
CREATE INDEX IF NOT EXISTS directory_state ON directories(root,state);
CREATE TABLE IF NOT EXISTS entries (
 root TEXT NOT NULL, parent TEXT NOT NULL, name TEXT NOT NULL,
 object TEXT NOT NULL, flags INTEGER NOT NULL,
 PRIMARY KEY(root,parent,name),
 FOREIGN KEY(root,parent) REFERENCES directories(root,path) ON DELETE CASCADE
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS staged_entries (
 root TEXT NOT NULL, parent TEXT NOT NULL, name TEXT NOT NULL,
 object TEXT NOT NULL, flags INTEGER NOT NULL, child_path TEXT NOT NULL,
 PRIMARY KEY(root,parent,name),
 FOREIGN KEY(root,parent) REFERENCES directories(root,path) ON DELETE CASCADE
) WITHOUT ROWID;
`

func openIndexStore(path string) (*indexStore, string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, "", err
	}
	open := func() (*indexStore, error) {
		// One connection serializes writers and makes connection-local pragmas
		// reliable. Queries run against memory and never wait on this connection.
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		fail := func(err error) (*indexStore, error) { db.Close(); return nil, err }
		if _, err = db.Exec(`PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;`); err != nil {
			return fail(err)
		}
		var version int
		if err = db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
			return fail(err)
		}
		if version > 2 {
			return fail(errors.New("索引数据库版本较新，请使用新版应用"))
		}
		if version == 0 {
			if _, err = db.Exec(`PRAGMA auto_vacuum=INCREMENTAL`); err != nil {
				return fail(err)
			}
		}
		if _, err = db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
			return fail(err)
		}
		if _, err = db.Exec(storeSchema); err != nil {
			return fail(err)
		}
		if version < 2 {
			tx, migrationErr := db.Begin()
			if migrationErr != nil {
				return fail(migrationErr)
			}
			if _, migrationErr = tx.Exec(`ALTER TABLE roots ADD COLUMN watch_id TEXT NOT NULL DEFAULT ''; PRAGMA user_version=2;`); migrationErr != nil {
				tx.Rollback()
				return fail(migrationErr)
			}
			if migrationErr = tx.Commit(); migrationErr != nil {
				return fail(migrationErr)
			}
		} else if _, err = db.Exec(`PRAGMA user_version=2`); err != nil {
			return fail(err)
		}
		if err = os.Chmod(path, 0600); err != nil {
			return fail(err)
		}
		return &indexStore{db}, nil
	}
	s, err := open()
	if err == nil {
		return s, "", nil
	}
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code()&255 != 11 && se.Code()&255 != 26 {
		return nil, "", err
	}
	// Preserve a corrupt derived index and its WAL; never discard user config.
	backup := path + ".corrupt-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if renameErr := os.Rename(path+suffix, backup+suffix); renameErr != nil && !os.IsNotExist(renameErr) {
			return nil, "", fmt.Errorf("保留损坏索引失败：%w", renameErr)
		}
	}
	s, err = open()
	return s, "索引数据库损坏，原文件已保留到 " + backup + "，已重新创建索引数据库", err
}

func objectText(id uint64) string { return strconv.FormatUint(id, 10) }

func (s *indexStore) prepareRoot(ctx context.Context, root Root, volume string, object uint64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var previousVolume, previousObject string
	err = tx.QueryRowContext(ctx, `SELECT volume,object FROM roots WHERE id=?`, root.ID).Scan(&previousVolume, &previousObject)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && (previousVolume != volume || previousObject != objectText(object)) {
		if _, err = tx.ExecContext(ctx, `DELETE FROM roots WHERE id=?`, root.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO roots(id,path,volume,object) VALUES(?,?,?,?)`, root.ID, root.Path, volume, objectText(object)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO directories(root,path,parent,name,object) VALUES(?,?,NULL,?,?)`, root.ID, root.Path, filepath.Base(root.Path), objectText(object)); err != nil {
		return err
	}
	return tx.Commit()
}

// load reconstructs only committed listings. State 0/1/3 is the durable queue:
// pending, interrupted, or failed; only state 2 is reusable without enumerating.
func (s *indexStore) load(ctx context.Context, root Root) (*tree, map[string]bool, error) {
	t := &tree{}
	var journal, checkpoint, object string
	if err := s.db.QueryRowContext(ctx, `SELECT volume,journal,checkpoint,object,watch_id FROM roots WHERE id=?`, root.ID).Scan(&t.Volume, &journal, &checkpoint, &object, &t.WatchID); err != nil {
		return nil, nil, err
	}
	var err error
	if t.Journal, err = strconv.ParseUint(journal, 10, 64); err != nil {
		return nil, nil, err
	}
	if t.Checkpoint, err = strconv.ParseUint(checkpoint, 10, 64); err != nil {
		return nil, nil, err
	}
	id, err := strconv.ParseUint(object, 10, 64)
	if err != nil {
		return nil, nil, err
	}
	t.Nodes = []node{{Name: filepath.Base(root.Path), Fold: folded(filepath.Base(root.Path)), Object: id, Flags: flagDir}}
	complete, blocked := map[string]bool{}, map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `SELECT path,state,error FROM directories WHERE root=?`, root.ID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var path, message string
		var state int
		if err = rows.Scan(&path, &state, &message); err != nil {
			break
		}
		complete[path] = state == 2
		blocked[path] = state == 3 || message != ""
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil || readErr != nil {
		return nil, nil, errors.Join(err, readErr)
	}
	if blocked[root.Path] {
		t.Nodes[0].Flags |= flagBlocked
	}
	ids := map[string]uint32{root.Path: 0}
	rows, err = s.db.QueryContext(ctx, `SELECT parent,name,object,flags FROM entries WHERE root=? ORDER BY length(parent),parent,name`, root.ID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var parent, name, object string
		var flags uint8
		if err = rows.Scan(&parent, &name, &object, &flags); err != nil {
			return nil, nil, err
		}
		parentID, ok := ids[parent]
		if !ok || !validEntryName(name) || !within(root.Path, parent) {
			return nil, nil, errors.New("索引数据库目录关系无效")
		}
		if len(t.Nodes) >= maxNodes {
			return nil, nil, errors.New("索引超过一千万条，请缩小索引范围")
		}
		objectID, parseErr := strconv.ParseUint(object, 10, 64)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		path := filepath.Join(parent, name)
		if strings.HasPrefix(name, ".") {
			flags |= flagHidden
		}
		if blocked[path] {
			flags |= flagBlocked
		}
		if flags&flagDir != 0 && flags&flagLink == 0 {
			ids[path] = uint32(len(t.Nodes))
		}
		t.Nodes = append(t.Nodes, node{Name: name, Fold: folded(name), Object: objectID, Parent: parentID, Flags: flags})
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	return t, complete, sortTree(ctx, t)
}

func deleteStoredSubtree(ctx context.Context, tx *sql.Tx, root, path string) error {
	_, err := tx.ExecContext(ctx, `WITH RECURSIVE removed(path) AS (
 SELECT path FROM directories WHERE root=? AND path=?
	 UNION ALL SELECT d.path FROM removed r CROSS JOIN directories d ON d.root=? AND d.parent=r.path
) DELETE FROM directories WHERE root=? AND path IN (SELECT path FROM removed)`, root, path, root, root)
	return err
}

func (s *indexStore) prune(ctx context.Context, root Root, skip func(string, uint8) bool) error {
	// Collect before mutating: the single connection cannot execute inside rows.
	rows, err := s.db.QueryContext(ctx, `SELECT parent,name,flags FROM entries WHERE root=?`, root.ID)
	if err != nil {
		return err
	}
	type entry struct{ parent, name string }
	var removed []entry
	for rows.Next() {
		var parent, name string
		var flags uint8
		if err = rows.Scan(&parent, &name, &flags); err != nil {
			break
		}
		if !skip(parent, flagDir) && skip(filepath.Join(parent, name), flags) {
			removed = append(removed, entry{parent, name})
		}
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil || readErr != nil {
		return errors.Join(err, readErr)
	}
	if len(removed) == 0 && !skip(root.Path, flagDir) {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if skip(root.Path, flagDir) {
		_, err = tx.ExecContext(ctx, `DELETE FROM roots WHERE id=?`, root.ID)
	} else {
		for _, item := range removed {
			if err = deleteStoredSubtree(ctx, tx, root.ID, filepath.Join(item.parent, item.name)); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM entries WHERE root=? AND parent=? AND name=?`, root.ID, item.parent, item.name); err != nil {
				return err
			}
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Invalidate before starting disk IO, so a crash during a reconciliation also
// resumes that reconciliation rather than treating an old listing as current.
func (s *indexStore) preparePass(ctx context.Context, root Root, dirty []string, resume bool) (map[string]bool, error) {
	return s.prepareChanges(ctx, root, dirty, nil, resume)
}

func (s *indexStore) prepareChanges(ctx context.Context, root Root, dirty, direct []string, resume bool) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path,state FROM directories WHERE root=?`, root.ID)
	if err != nil {
		return nil, err
	}
	complete := map[string]bool{}
	for rows.Next() {
		var path string
		var state int
		if err = rows.Scan(&path, &state); err != nil {
			break
		}
		complete[path] = state == 2
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil || readErr != nil {
		return nil, errors.Join(err, readErr)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if !resume {
		ancestors, recursive := map[string]bool{}, map[string]bool{}
		for _, list := range [][]string{dirty, direct} {
			for _, changed := range list {
				if changed == "" || !within(root.Path, changed) {
					continue
				}
				for p := changed; ; p = filepath.Dir(p) {
					ancestors[p] = true
					if p == root.Path {
						break
					}
				}
			}
		}
		for _, p := range dirty {
			recursive[p] = true
		}
		for path := range complete {
			affected := len(dirty) == 0 && len(direct) == 0 || ancestors[path]
			if !affected && len(recursive) > 0 {
				for p := path; ; p = filepath.Dir(p) {
					if recursive[p] {
						affected = true
						break
					}
					if p == root.Path || filepath.Dir(p) == p {
						break
					}
				}
			}
			if affected {
				complete[path] = false
				if _, err = tx.ExecContext(ctx, `UPDATE directories SET state=0 WHERE root=? AND path=?`, root.ID, path); err != nil {
					return nil, err
				}
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE roots SET active=1 WHERE id=?`, root.ID); err != nil {
		return nil, err
	}
	return complete, tx.Commit()
}

func (s *indexStore) finishPass(ctx context.Context, root Root, t *tree) error {
	err := s.saveCheckpoint(ctx, root, t)
	if err == nil {
		// Reclaim staging pages after a pass. No database rewrite or exclusive
		// VACUUM is needed, and committed directory state already survives exits.
		var rows *sql.Rows
		rows, err = s.db.QueryContext(ctx, `PRAGMA incremental_vacuum`)
		if err == nil {
			// This pragma yields one row per reclaimed page; Exec would stop
			// stepping after the first row and leave most staging pages behind.
			for rows.Next() {
			}
			err = errors.Join(rows.Err(), rows.Close())
		}
	}
	return err
}

// A legacy snapshot contains a completed baseline, never an interrupted queue.
// Import in one transaction; cancellation leaves the old snapshot untouched.
func (s *indexStore) importSnapshot(ctx context.Context, root Root, t *tree) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	dirs, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO directories(root,path,parent,name,object,state) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer dirs.Close()
	entries, err := tx.PrepareContext(ctx, `INSERT INTO entries(root,parent,name,object,flags) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer entries.Close()
	for i, n := range t.Nodes {
		if n.Flags&flagDir == 0 || n.Flags&flagLink != 0 {
			continue
		}
		var parent any
		if i > 0 {
			parent = t.path(root.Path, n.Parent)
		}
		state := 2
		if n.Flags&flagBlocked != 0 {
			state = 3
		}
		if _, err = dirs.ExecContext(ctx, root.ID, t.path(root.Path, uint32(i)), parent, n.Name, objectText(n.Object), state); err != nil {
			return err
		}
	}
	for i, n := range t.Nodes {
		if i == 0 {
			continue
		}
		if _, err = entries.ExecContext(ctx, root.ID, t.path(root.Path, n.Parent), n.Name, objectText(n.Object), n.Flags&^flagBlocked); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE roots SET active=0,journal=?,checkpoint=?,updated=?,watch_id=? WHERE id=?`, objectText(t.Journal), objectText(t.Checkpoint), nowMillis(), t.WatchID, root.ID); err != nil {
		return err
	}
	return tx.Commit()
}

type stagedEntry struct {
	dirItem
	child string
}
type directoryWriter struct {
	store      *indexStore
	root, path string
	started    time.Time
	batch      []stagedEntry
}

func (s *indexStore) beginDirectory(ctx context.Context, root, path string) (*directoryWriter, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM staged_entries WHERE root=? AND parent=?`, root, path); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE directories SET state=1 WHERE root=? AND path=?`, root, path); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &directoryWriter{store: s, root: root, path: path, started: time.Now()}, nil
}

func (w *directoryWriter) add(ctx context.Context, item dirItem) error {
	entry := stagedEntry{dirItem: item}
	if item.Flags&flagDir != 0 && item.Flags&flagLink == 0 {
		entry.child = filepath.Join(w.path, item.Name)
	}
	w.batch = append(w.batch, entry)
	if len(w.batch) >= 1024 {
		return w.flush(ctx)
	}
	return nil
}

func (w *directoryWriter) flush(ctx context.Context) error {
	if len(w.batch) == 0 {
		return nil
	}
	tx, err := w.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO staged_entries(root,parent,name,object,flags,child_path) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range w.batch {
		if _, err = stmt.ExecContext(ctx, w.root, w.path, item.Name, objectText(item.Object), item.Flags, item.child); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		w.batch = w.batch[:0]
	}
	return err
}

func (w *directoryWriter) commit(ctx context.Context, directories, files int) error {
	if err := w.flush(ctx); err != nil {
		return err
	}
	tx, err := w.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Removed, replaced or newly-linked children invalidate their entire old
	// subtree. A failed enumeration never reaches this transaction.
	rows, err := tx.QueryContext(ctx, `SELECT d.path FROM directories d LEFT JOIN staged_entries s
 ON s.root=d.root AND s.parent=d.parent AND s.name=d.name AND s.object=d.object AND s.child_path=d.path
 WHERE d.root=? AND d.parent=? AND s.name IS NULL`, w.root, w.path)
	if err != nil {
		return err
	}
	var removed []string
	for rows.Next() {
		var path string
		if err = rows.Scan(&path); err != nil {
			break
		}
		removed = append(removed, path)
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil || readErr != nil {
		return errors.Join(err, readErr)
	}
	for _, path := range removed {
		if err = deleteStoredSubtree(ctx, tx, w.root, path); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		`DELETE FROM entries WHERE root=? AND parent=?`,
		`INSERT INTO entries(root,parent,name,object,flags) SELECT root,parent,name,object,flags FROM staged_entries WHERE root=? AND parent=?`,
		`INSERT OR IGNORE INTO directories(root,path,parent,name,object) SELECT root,child_path,parent,name,object FROM staged_entries WHERE root=? AND parent=? AND child_path<>''`,
		`DELETE FROM staged_entries WHERE root=? AND parent=?`,
	} {
		if _, err = tx.ExecContext(ctx, statement, w.root, w.path); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE directories SET state=2,elapsed=?,directories=?,files=?,error='' WHERE root=? AND path=?`, time.Since(w.started).Milliseconds(), directories, files, w.root, w.path); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *indexStore) failDirectory(ctx context.Context, root, path string, readErr error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE directories SET state=3,error=? WHERE root=? AND path=?`, readErr.Error(), root, path); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM staged_entries WHERE root=? AND parent=?`, root, path); err != nil {
		return err
	}
	return tx.Commit()
}

// Bounded, ordered calibration batches avoid scheduling a full rescan on a timer.
func (s *indexStore) calibrationPaths(ctx context.Context, root, after string, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM directories WHERE root=? AND path>? ORDER BY path LIMIT ?`, root, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var p string
		if err = rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

func (s *indexStore) saveCheckpoint(ctx context.Context, root Root, t *tree) error {
	_, err := s.db.ExecContext(ctx, `UPDATE roots SET active=0,journal=?,checkpoint=?,updated=?,watch_id=? WHERE id=?`, objectText(t.Journal), objectText(t.Checkpoint), nowMillis(), t.WatchID, root.ID)
	return err
}

func (s *indexStore) hasPending(ctx context.Context, root string) (bool, error) {
	var pending bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM directories WHERE root=? AND state IN (0,1,3))`, root).Scan(&pending)
	return pending, err
}
