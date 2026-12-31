package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type rootIndex struct {
	Root
	data                            *tree
	done                            chan struct{}
	status, mode, volume, lastError string
	count                           int
	issues                          []Issue
	issueCount                      int
	updated                         int64
	available                       bool
	cancel                          context.CancelFunc
	scanning                        *ScanProgress
	batch                           *ScanBatch
	timings                         *scanTimings
	readCancel                      context.CancelFunc
	dirty                           chan watchNotice
	queueMu                         sync.Mutex
	paused                          bool
}
type watchNotice struct {
	Reason     string
	Paths      []string
	Direct     []string
	Files      []string
	Checkpoint uint64
	Full       bool
	Err        error
}

// Pending paths stay bounded; a real capacity loss still requires recovery.
const maxPendingPaths = 16384

func mergeNotices(a, b watchNotice) watchNotice {
	// Explicit requests and recovery must survive coalescing with ordinary events.
	if noticePriority(b.Reason) > noticePriority(a.Reason) {
		a.Reason = b.Reason
	}
	a.Checkpoint = max(a.Checkpoint, b.Checkpoint)
	a.Full = a.Full || b.Full
	if b.Err != nil {
		a.Err = b.Err
	}
	if a.Full {
		a.Paths, a.Direct = nil, nil
		return a
	}
	unique := func(left, right []string) []string {
		seen := make(map[string]bool, len(left)+len(right))
		out := make([]string, 0, len(left)+len(right))
		for _, list := range [][]string{left, right} {
			for _, p := range list {
				if !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
			}
		}
		return out
	}
	a.Paths = unique(a.Paths, b.Paths)
	a.Direct = unique(a.Direct, b.Direct)
	a.Files = unique(a.Files, b.Files)
	if len(a.Files) > maxPendingPaths {
		a.Files = nil // Listing differences still identify newly indexed files.
	}
	if len(a.Paths)+len(a.Direct) > maxPendingPaths {
		a.Full = true
		a.Reason = "recovery"
		a.Paths, a.Direct = nil, nil
	}
	return a
}

func (r *rootIndex) enqueue(n watchNotice) {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	n = mergeNotices(watchNotice{}, n)
	// Compact pending notifications instead of treating a full wakeup channel
	// as lost filesystem history. The consumer may drain concurrently.
	for {
		select {
		case old := <-r.dirty:
			n = mergeNotices(n, old)
		default:
			r.dirty <- n
			return
		}
	}
}

type Engine struct {
	large           *largeSession
	mu              sync.Mutex
	configureMu     sync.Mutex
	ctx             context.Context
	cancel          context.CancelFunc
	cache, config   string
	indexPath       string
	store           *indexStore
	storeDone       chan struct{}
	storageError    string
	roots           []*rootIndex
	owners          map[string]*ownerState
	generation      uint64
	closed          bool
	configError     string
	skipConfig      SkipConfiguration
	skipConfigError string
	skipRules       []SkipRule
	skipPaths       atomic.Pointer[skipMatcher]
	workers         sync.WaitGroup
	scanSlots       chan struct{}
	notify          func()
	signals         chan struct{}
	scanHistory     []*ScanRecord
	scanSequence    uint64
	batchHistory    []*ScanBatch
	batchSequence   uint64
	scanPause       scanPauseConfig
	scanPauseError  string
	indexedFiles    []IndexedFile
}

func New(cache, config string, notify func()) (*Engine, error) {
	return NewWithIndexPath(cache, config, filepath.Join(filepath.Dir(config), "search", "index.db"), notify)
}

func NewWithIndexPath(cache, config, indexPath string, notify func()) (*Engine, error) {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{ctx: ctx, cancel: cancel, cache: cache, config: config, indexPath: indexPath, owners: map[string]*ownerState{}, generation: 1, scanSlots: make(chan struct{}, 2), notify: notify, signals: make(chan struct{}, 1)}
	if err := os.MkdirAll(cache, 0700); err != nil {
		cancel()
		return nil, err
	}
	var err error
	e.store, e.storageError, err = openIndexStore(indexPath)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("打开索引数据库失败：%w", err)
	}
	e.storeDone = make(chan struct{})
	e.loadSkips()
	e.loadScanPause()
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		pending := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-e.signals:
				pending = true
			case <-ticker.C:
				if pending && e.notify != nil {
					pending = false
					e.notify()
				}
			}
		}
	}()
	var roots []Root
	f, err := os.Open(config)
	if err == nil {
		defer f.Close()
		decoder := json.NewDecoder(io.LimitReader(f, 64<<10))
		info, statErr := f.Stat()
		if statErr != nil {
			err = statErr
		} else if info.Size() > 64<<10 {
			err = errors.New("索引范围配置过大")
		} else {
			err = decoder.Decode(&roots)
			if err == nil {
				var extra any
				if decoder.Decode(&extra) != io.EOF {
					err = errors.New("索引范围配置包含多余数据")
				}
			}
		}
		if err == nil {
			err = e.configure(roots, false)
		}
	}
	if err != nil && !os.IsNotExist(err) {
		e.configError = fmt.Sprintf("读取搜索范围失败，请重新保存索引范围：%v", err)
	}
	return e, nil
}
func (e *Engine) signal() {
	select {
	case e.signals <- struct{}{}:
	default:
	}
}

func (e *Engine) Configure(roots []Root) error { return e.configure(roots, true) }
func (e *Engine) configure(roots []Root, persist bool) error {
	e.configureMu.Lock()
	defer e.configureMu.Unlock()
	var err error
	if persist {
		roots, err = validateRoots(roots)
		if err != nil {
			return err
		}
	} else {
		if len(roots) > maxRoots {
			return errors.New("索引范围配置过多")
		}
		// An offline removable root is a valid saved configuration. It must not
		// prevent other roots from loading, or silently disappear on restart.
		for i := range roots {
			if !filepath.IsAbs(roots[i].Path) || networkPath(roots[i].Path) {
				return errors.New("索引范围配置无效")
			}
			roots[i].Path = filepath.Clean(roots[i].Path)
			roots[i].ID = rootID(roots[i].Path)
		}
	}
	if persist {
		if err = saveConfig(e.config, roots); err != nil {
			return err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrCancelled
	}
	e.updateSkipMatcherLocked(roots)
	old := map[string]*rootIndex{}
	for _, r := range e.roots {
		old[r.ID] = r
	}
	next := make([]*rootIndex, 0, len(roots))
	for _, config := range roots {
		if r := old[config.ID]; r != nil && r.Fast == config.Fast {
			next = append(next, r)
			delete(old, r.ID)
			continue
		}
		r := &rootIndex{Root: config, status: "building", mode: "scan", dirty: make(chan watchNotice, 64), paused: e.scanPause.contains(config.ID)}
		// A mode change must finish the previous writer for this root before
		// another worker restores or updates the same durable queue.
		previous := old[config.ID]
		if previous != nil {
			previous.cancel()
		}
		next = append(next, r)
		e.startRootLocked(r, previous, false)
	}
	for _, r := range old {
		r.cancel()
	}
	e.roots = next
	e.configError = ""
	e.generation++
	e.signal()
	return nil
}

func saveConfig(path string, roots any) error {
	data, err := json.Marshal(roots)
	if err != nil {
		return err
	}
	if len(data) > 64<<10 {
		return errors.New("索引范围配置过大，请减少目录")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".search-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return replaceSnapshot(f.Name(), path)
}

func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := State{Stopped: e.scanPause.All, ControlError: e.scanPauseError, Roots: make([]RootState, 0, len(e.roots)), Generation: strconv.FormatUint(e.generation, 10), FastAvailable: fastAvailable(), ConfigError: e.configError, IndexError: e.storageError, SkipRules: append([]SkipRule{}, e.skipRules...), SkipConfiguration: cloneSkipConfiguration(e.skipConfig), SkipConfigError: e.skipConfigError}
	s.ScanHistory = make([]ScanRecord, 0, len(e.scanHistory))
	for _, record := range e.scanHistory {
		copy := *record
		if copy.Status == "reading" {
			copy.Elapsed = max(0, nowMillis()-copy.Started)
		}
		s.ScanHistory = append(s.ScanHistory, copy)
	}
	s.ScanTimings = e.directoryTimingsLocked()
	for _, r := range e.roots {
		var scanning *ScanProgress
		if r.scanning != nil {
			copy := *r.scanning
			copy.Elapsed = max(0, nowMillis()-copy.Started)
			scanning = &copy
		}
		s.Roots = append(s.Roots, RootState{Scanning: scanning, Root: r.Root, Volume: r.volume, Mode: r.mode, Status: r.displayStatus(), Count: r.count, Issues: append([]Issue{}, r.issues...), IssueCount: r.issueCount, Updated: r.updated, Error: r.lastError})
	}
	return s
}

func (e *Engine) Rebuild(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrCancelled
	}
	for _, r := range e.roots {
		if r.ID == id {
			r.enqueue(watchNotice{Full: true, Reason: "manual"})
			return nil
		}
	}
	return errors.New("索引范围不存在")
}
func (e *Engine) Hint() {
	e.hint("recovery")
}
func (e *Engine) Refresh() {
	e.hint("manual")
}
func (e *Engine) hint(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.roots {
		r.enqueue(watchNotice{Full: true, Reason: reason})
	}
}
func (e *Engine) Close() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	e.cancel()
	for _, o := range e.owners {
		if o.current != nil {
			o.current.cancel()
		}
	}
	e.mu.Unlock()
	if e.store != nil {
		go func() {
			e.workers.Wait()
			e.store.db.Close()
			close(e.storeDone)
		}()
	}
}
func (e *Engine) Wait() {
	e.workers.Wait()
	if e.storeDone != nil {
		<-e.storeDone
	}
}

func (e *Engine) indexRoot(ctx context.Context, r *rootIndex, continuing bool) {
	var current *tree
	var prunedMatcher *skipMatcher
	var err error
	volume := ""
	resume, restored := true, false
	// Restoring a baseline never proves changes made while the app was closed
	// are covered. Finish its durable queue first, then reconcile in background.
	startupCalibration := false
	checkpoint := uint64(0)
	// Monitoring begins before the first scan. Full queues collapse to a full
	// reconciliation, so notification loss never silently advances a checkpoint.
	notify := func(n watchNotice) { e.enqueueWatch(r, n) }
	var watchCancel context.CancelFunc
	var mode string
	var watch watchState
	var watchErr error
	startWatch := func() {
		if watchCancel != nil {
			watchCancel()
			if watch.Stopped != nil {
				<-watch.Stopped
			}
			// Pending paths still need processing, but old-source positions may
			// not advance a newly-created event database.
			r.queueMu.Lock()
			pending := watchNotice{}
		drainOld:
			for {
				select {
				case n := <-r.dirty:
					n.Checkpoint = 0
					pending = mergeNotices(pending, n)
				default:
					break drainOld
				}
			}
			if pending.Full || pending.Err != nil || len(pending.Paths)+len(pending.Direct) > 0 {
				r.dirty <- pending
			}
			r.queueMu.Unlock()
		}
		var wc context.Context
		wc, watchCancel = context.WithCancel(ctx)
		watch, watchErr = watchRoot(wc, r.Path, current, notify)
		mode = watch.Mode
		checkpoint = watch.Checkpoint
		if mode == "" {
			mode = "scan"
		}
	}
	defer func() {
		if watchCancel != nil {
			watchCancel()
			if watch.Stopped != nil {
				<-watch.Stopped
			}
		}
	}()
	var native *nativeScanner
	var nativeErr error
	defer func() {
		if native != nil {
			native.Close()
		}
	}()
	e.mu.Lock()
	r.mode = mode
	r.volume = volume
	e.mu.Unlock()
	periodic := time.NewTicker(24 * time.Hour)
	defer periodic.Stop()
	retry := time.NewTicker(5 * time.Second)
	defer retry.Stop()
	calibration := time.NewTimer(time.Hour)
	calibration.Stop()
	defer calibration.Stop()
	sweepTick := time.NewTicker(2 * time.Second)
	defer sweepTick.Stop()
	sweepActive, sweepAfter := false, ""
	lastEvent := time.Now()
	var dirty, direct, changedFiles []string
	reason := "initial"
	if continuing {
		reason = "resume"
	}
	defer func() {
		e.mu.Lock()
		status := "cancelled"
		if r.paused {
			status = "stopped"
		}
		e.finishBatchLocked(r, status, "", false)
		e.mu.Unlock()
		e.signal()
	}()
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case e.scanSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		// A USN wakeup may only advance the journal cursor. Publish it only
		// after actual directory work, a relevant update, or an error is known.
		quiet := native != nil && reason == "changes" && len(dirty) == 1 && dirty[0] == "" && len(direct) == 0
		e.beginBatch(r, reason, dirty, direct, quiet)
		volume, err = volumeID(r.Path)
		var info os.FileInfo
		var object uint64
		if err == nil {
			info, err = os.Lstat(r.Path)
			if err == nil && !info.IsDir() {
				err = errors.New("索引范围已不再是普通目录")
			}
			if err == nil {
				object, err = pathObjectID(r.Path, info)
			}
		}
		if err == nil {
			if current != nil && (current.Volume != volume || current.Nodes[0].Object != object) {
				e.mu.Lock()
				r.available = false
				e.generation++
				e.mu.Unlock()
			}
			err = e.store.prepareRoot(ctx, r.Root, volume, object)
		}
		if err == nil && (!restored || current == nil || current.Volume != volume || current.Nodes[0].Object != object) {
			current = nil
			var complete map[string]bool
			// Publish the committed snapshot before pruning skipped subtrees. Prune
			// can be expensive for a large restored index; keeping the cached count
			// visible prevents startup from looking stuck at zero.
			if !e.isSkipped(r.Path) && !hiddenDirectory(r.Path, true) {
				current, complete, err = e.store.load(ctx, r.Root)
				if err == nil && len(current.Nodes) == 1 && !complete[r.Path] {
					legacy, loadErr := loadSnapshot(ctx, filepath.Join(e.cache, r.ID+".idx"), volume)
					if loadErr == nil && legacy.Nodes[0].Object == object {
						legacy, err = pruneSkipped(ctx, r.Path, legacy, e.skipPaths.Load())
						if err == nil {
							err = e.store.importSnapshot(ctx, r.Root, legacy)
						}
						if err == nil {
							current = legacy
							complete[r.Path] = true
						}
					}
				}
				if err == nil {
					startupCalibration = len(current.Nodes) > 1 || complete[r.Path]
					if startupCalibration && reason == "initial" {
						e.mu.Lock()
						r.batch.Reason = "startup"
						e.mu.Unlock()
					}
					checkpoint = current.Checkpoint
					err = e.publishCached(ctx, r, current)
				}
			}
			if err == nil {
				matcher := e.skipPaths.Load()
				err = e.store.prune(ctx, r.Root, func(p string, flags uint8) bool { return matcher.matches(p) || hiddenDirectory(p, flags&flagDir != 0) })
				if err == nil {
					prunedMatcher = matcher
				}
			}
			if err == nil {
				restored, resume = true, true
			}
		}
		if watchCancel == nil {
			startWatch()
			startupCalibration = startupCalibration && !watch.Resumed
		}
		e.mu.Lock()
		r.status = "building"
		if r.data != nil && r.available {
			r.status = "catching_up"
		}
		r.volume = volume
		e.mu.Unlock()
		e.signal()
		passMatcher := e.skipPaths.Load()
		lastProgress, lastPublication := time.Now(), time.Now()
		publicationInterval := 2 * time.Second
		progress := func(n int) {
			if time.Since(lastProgress) < 200*time.Millisecond {
				return
			}
			lastProgress = time.Now()
			e.mu.Lock()
			if !r.available {
				r.count = n
			}
			e.mu.Unlock()
			e.signal()
			if time.Since(lastPublication) >= publicationInterval {
				publicationStart := time.Now()
				if cached, _, loadErr := e.store.load(ctx, r.Root); loadErr == nil {
					_ = e.publishCached(ctx, r, cached)
				}
				lastPublication = time.Now()
				publicationInterval = max(2*time.Second, time.Since(publicationStart)*5)
			}
		}
		control := &scanControl{skip: e.isSkipped, begin: func(p string) (context.Context, func(int, int), func()) { return e.beginDirectory(ctx, r, p) }, scope: func(paths, dirs []string) { e.batchScope(r, paths, dirs) }, store: e.store, rootID: r.ID}
		if reason == "changes" && !resume && !continuing && !startupCalibration && current != nil {
			control.changedFiles = make(map[string]bool, len(changedFiles))
			for _, path := range changedFiles {
				control.changedFiles[path] = true
			}
		}
		changedFiles = nil
		if err == nil && native == nil && nativeErr == nil && r.Fast && fastAvailable() && !e.isSkipped(r.Path) {
			native, nativeErr = startNative(ctx, r.Path, e.cache, notify)
			if native != nil && resume {
				// USN validates its identity/range before using this checkpoint.
				resume, startupCalibration = false, false
				if current != nil && current.Journal != 0 {
					dirty = []string{""}
				} else {
					dirty = nil
				}
			}
		}
		if err == nil && (native == nil || resume) && !e.isSkipped(r.Path) && !hiddenDirectory(r.Path, true) {
			control.complete, err = e.store.prepareChanges(ctx, r.Root, dirty, direct, resume)
		}
		scanCtx := context.WithValue(ctx, scanControlKey{}, control)
		var result scanResult
		if err != nil {
			// Leave committed directory state intact for a later retry.
		} else if native != nil && !resume {
			result, err = native.Scan(scanCtx, current, dirty, direct, progress)
			if err != nil && ctx.Err() == nil {
				control.indexedFiles = nil
				nativeErr = err
				native.Close()
				native = nil
				control.complete, err = e.store.preparePass(ctx, r.Root, nil, false)
				if err == nil {
					result, err = scan(scanCtx, r.Path, current, nil, e.cache, progress)
				}
			}
		} else {
			result, err = scan(scanCtx, r.Path, current, dirty, e.cache, progress)
		}
		if err == nil && prunedMatcher != e.skipPaths.Load() {
			matcher := e.skipPaths.Load()
			err = e.store.prune(ctx, r.Root, func(p string, flags uint8) bool { return matcher.matches(p) || hiddenDirectory(p, flags&flagDir != 0) })
			if err == nil {
				prunedMatcher = matcher
			}
		}
		if err == nil && !e.isSkipped(r.Path) && !hiddenDirectory(r.Path, true) {
			if native == nil {
				result.Tree.Checkpoint = checkpoint
				result.Tree.WatchID = watch.Identity
				if (startupCalibration || continuing) && (resume || len(dirty) > 0 || len(direct) > 0) {
					// A restored cache without valid history is not a baseline
					// for this new event stream until the full catch-up finishes.
					result.Tree.Checkpoint, result.Tree.WatchID = 0, ""
				}
			}
			if result.Unchanged {
				err = e.store.saveCheckpoint(ctx, r.Root, result.Tree)
			} else {
				err = e.store.finishPass(ctx, r.Root, result.Tree)
			}
		}
		<-e.scanSlots
		if ctx.Err() != nil {
			return
		}
		candidates, candidateNames := map[string]bool{}, map[string]bool{}
		for _, path := range control.indexedFiles {
			candidates[path], candidateNames[filepath.Base(path)] = true, true
		}
		// A rule may change while scanning or while pruning. Only publish a
		// tree checked against the same immutable matcher under the lock.
		for {
			matcher := e.skipPaths.Load()
			if err == nil && (!result.Unchanged || matcher != passMatcher) {
				result.Unchanged = false
				result.Tree, err = pruneSkipped(ctx, r.Path, result.Tree, matcher)
			}
			e.mu.Lock()
			if matcher == e.skipPaths.Load() {
				break
			}
			e.mu.Unlock()
		}
		r.scanning = nil
		r.readCancel = nil
		publishedCount := 0
		var indexedFiles []string
		if err == nil && result.Unchanged {
			publishedCount = r.count
		} else if err == nil {
			for i, n := range result.Tree.Nodes {
				if i > 0 && n.Flags&flagBlocked == 0 {
					publishedCount++
					if n.Flags&(flagDir|flagLink) == 0 && candidateNames[n.Name] {
						path := result.Tree.path(r.Path, uint32(i))
						if candidates[path] {
							indexedFiles = append(indexedFiles, path)
						}
					}
				}
			}
		}
		if err != nil {
			r.lastError = err.Error()
			r.status = "error"
			if os.IsNotExist(err) {
				r.status = "offline"
			}
			r.available = false
		} else {
			current = result.Tree

			r.data = current
			r.volume = current.Volume
			r.count = publishedCount
			if !result.Unchanged {
				r.issues = result.Issues
				r.issueCount = result.IssueCount
			}
			r.updated = nowMillis()
			r.status = "ready"
			r.lastError = ""
			r.available = true
			r.mode = mode
			if native != nil {
				r.mode = "ntfs-usn"
			}
			if r.issueCount > 0 {
				r.status = "partial"
			}
			if watchErr != nil && native == nil {
				r.status = "partial"
				r.lastError = "实时监控不可用，已启用定期校准：" + watchErr.Error()
			}
			if e.isSkipped(r.Path) || hiddenDirectory(r.Path, true) {
				r.status = "skipped"
				r.available = false
				r.lastError = ""
			}
			if nativeErr != nil {
				r.lastError = "NTFS 加速不可用，已使用普通扫描：" + nativeErr.Error()
			}
			if continuing && (resume || len(dirty)+len(direct) > 0) && r.status == "ready" {
				r.status = "catching_up"
			}
			if r.available {
				e.addIndexedFilesLocked(r.ID, indexedFiles)
			}
		}
		if err != nil || !result.Unchanged {
			e.generation++
		}
		e.finishBatchLocked(r, r.status, r.lastError, result.Unchanged)
		e.mu.Unlock()
		e.signal()
		if err == nil && resume && startupCalibration {
			calibration.Reset(time.Second)
		}
		if err == nil && !resume && len(dirty) == 0 && len(direct) == 0 {
			continuing = false
			startupCalibration = false
			calibration.Stop()
		}
		resume = false
		// Retry unavailable roots without spinning; otherwise wait for actual
		// changes or the low-priority full sweep used to detect missed history.
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case <-calibration.C:
				if err == nil && startupCalibration {
					startupCalibration = false
					dirty, direct = nil, nil
					reason = "startup"
					break wait
				}
			case <-periodic.C:
				sweepActive, sweepAfter = true, ""
			case <-sweepTick.C:
				if !sweepActive || len(r.dirty) > 0 || time.Since(lastEvent) < 2*time.Second {
					continue
				}
				paths, sweepErr := e.store.calibrationPaths(ctx, r.ID, sweepAfter, 32)
				if sweepErr != nil {
					continue
				}
				if len(paths) == 0 {
					sweepActive = false
					continue
				}
				sweepAfter = paths[len(paths)-1]
				dirty, direct = nil, paths
				reason = "calibration"
				break wait
			case <-retry.C:
				if err != nil || watchErr != nil {
					startWatch()
					if err == nil && watchErr != nil {
						continue
					}
					if err != nil {
						restored, resume = false, true
					}
					dirty, direct = nil, nil
					reason = "recovery"
					break wait
				}
			case notice := <-r.dirty:
				lastEvent = time.Now()
				timer := time.NewTimer(300 * time.Millisecond)
			drain:
				for {
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case n := <-r.dirty:
						notice = mergeNotices(notice, n)
					case <-timer.C:
						break drain
					}
				}
				if notice.Err != nil {
					watchErr = notice.Err
				}
				checkpoint = max(checkpoint, notice.Checkpoint)
				dirty, direct = notice.Paths, notice.Direct
				changedFiles = notice.Files
				if notice.Full {
					dirty, direct = nil, nil
				}
				reason = notice.Reason
				if reason == "" {
					reason = "changes"
				}
				// A marker alone does not invalidate any directory listing.
				if !notice.Full && len(dirty) == 0 && len(direct) == 0 {
					continue
				}

				break wait
			}
		}
	}
}

func (e *Engine) enqueueWatch(r *rootIndex, n watchNotice) {
	if n.Full || n.Err != nil {
		n.Reason = "recovery"
	}
	// SQLite/WAL and other excluded directory writes must not trigger another
	// indexing pass. Coverage-loss and error notices still require calibration.
	if !n.Full && n.Err == nil {
		filter := func(input []string) []string {
			paths := make([]string, 0, len(input))
			for _, p := range input {
				if p == "" || !e.isSkipped(p) && !hiddenDirectory(p, true) {
					paths = append(paths, p)
				}
			}
			return paths
		}
		n.Paths, n.Direct = filter(n.Paths), filter(n.Direct)
		if len(n.Paths) == 0 && len(n.Direct) == 0 {
			return
		}
	}
	r.enqueue(n)
}

func (e *Engine) publishCached(ctx context.Context, r *rootIndex, t *tree) error {
	for {
		matcher := e.skipPaths.Load()
		pruned, err := pruneSkipped(ctx, r.Path, t, matcher)
		if err != nil {
			return err
		}
		count := 0
		for i, n := range pruned.Nodes {
			if i > 0 && n.Flags&flagBlocked == 0 {
				count++
			}
		}
		e.mu.Lock()
		if matcher != e.skipPaths.Load() {
			e.mu.Unlock()
			continue
		}
		r.data, r.count = pruned, count
		r.available = !e.isSkipped(r.Path) && !hiddenDirectory(r.Path, true)
		r.status = "catching_up"
		if r.paused {
			r.status = "stopping"
		}
		e.generation++
		e.mu.Unlock()
		e.signal()
		return nil
	}
}
