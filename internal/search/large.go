package search

import (
	"cmp"
	"container/heap"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Size scans share the search engine's platform readers, skip policy and lifecycle,
// but never enroll transient scopes in the user's name index.
type LargeFilter struct {
	Min      int64  `json:"min"`
	Max      int64  `json:"max"`
	Category string `json:"category"`
	Hidden   bool   `json:"hidden"`
}
type LargePage struct {
	Items    []Hit  `json:"items"`
	Scanned  int64  `json:"scanned"`
	Total    int    `json:"total"`
	Bytes    int64  `json:"bytes"`
	Issues   int    `json:"issues"`
	Complete bool   `json:"complete"`
	Stopped  bool   `json:"stopped"`
	Cached   bool   `json:"cached"`
	Error    string `json:"error"`
	Revision uint64 `json:"revision"`
}
type sizeFile struct {
	Name     string `json:"n"`
	Bytes    int64  `json:"b"`
	Modified int64  `json:"m"`
	Object   uint64 `json:"o"`
	Hidden   bool   `json:"h,omitempty"`
}
type sizeDir struct {
	path, volume string
	hidden       bool
	// Once published, each block and its files remain immutable.
	blocks   [][]sizeFile
	children []string
}
type sizeRef struct {
	dir  *sizeDir
	file *sizeFile
}

// Merge pre-sorted blocks lazily. Counting matches never allocates one
// reference per matching path, even when a custom range includes every file.
type runCursor struct {
	dir   *sizeDir
	files []sizeFile
}
type sizeRuns []runCursor

func (h sizeRuns) Len() int { return len(h) }
func (h sizeRuns) Less(i, k int) bool {
	if n := sizeOrder(h[i].files[0], h[k].files[0]); n != 0 {
		return n < 0
	}
	return h[i].dir.path < h[k].dir.path
}
func (h sizeRuns) Swap(i, k int) { h[i], h[k] = h[k], h[i] }
func (h *sizeRuns) Push(v any)   { *h = append(*h, v.(runCursor)) }
func (h *sizeRuns) Pop() any {
	last := len(*h) - 1
	v := (*h)[last]
	(*h)[last] = runCursor{}
	*h = (*h)[:last]
	return v
}

type largeView struct {
	runs     sizeRuns
	total    int
	filter   LargeFilter
	revision uint64
	refs     []sizeRef
	bytes    int64
}
type largeJob struct {
	ctx                          context.Context
	cancel                       context.CancelFunc
	roots                        []string
	notices                      *rootIndex
	skip                         *skipMatcher
	scope                        string
	identities                   []string
	scanned                      atomic.Int64
	mu                           sync.Mutex
	dirs                         map[string]*sizeDir
	preview                      map[string]*sizeDir
	revision                     uint64
	complete, stopped, monitored bool
	issues                       int
	problem                      string
}
type largeSession struct {
	owner, id string
	request   uint64
	job       *largeJob
	mu        sync.Mutex
	view      *largeView
	issued    map[string]Hit
}

func LocalSizeRoot(path string) bool { return filepath.IsAbs(path) && !networkPath(path) }

func (e *Engine) StartLarge(owner string, request uint64, roots []string, refresh bool) (string, error) {
	if len(roots) == 0 || len(roots) > maxRoots {
		return "", errors.New("没有可用的本地磁盘")
	}
	paths := slices.Clone(roots)
	for i, p := range paths {
		if !LocalSizeRoot(p) {
			return "", errors.New("请选择本地磁盘或目录")
		}
		paths[i] = filepath.Clean(p)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	var identities []string
	for _, path := range paths {
		if info, err := checkedDirectory(path); err == nil {
			volume, volErr := volumeID(path)
			object, objErr := pathObjectID(path, info)
			if volErr == nil && objErr == nil {
				identities = append(identities, path, volume, objectText(object))
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || request == 0 || e.large != nil && e.large.owner == owner && request <= e.large.request {
		return "", ErrCancelled
	}
	if e.skipConfigError != "" {
		return "", errors.New("请先检查全局搜索的跳过目录设置")
	}
	policy := &Engine{cache: e.cache, indexPath: e.indexPath, skipConfig: e.skipConfig}
	var records []Root
	for _, p := range paths {
		records = append(records, Root{Path: p})
	}
	policy.updateSkipMatcherLocked(records)
	skip := policy.skipPaths.Load()
	var job *largeJob
	if old := e.large; old != nil {
		prev := old.job
		prev.mu.Lock()
		if !refresh && prev.complete && prev.monitored && !prev.stopped && prev.problem == "" && len(identities) == 3*len(paths) && slices.Equal(identities, prev.identities) && slices.Equal(paths, prev.roots) && slices.Equal(skip.paths, prev.skip.paths) {
			job = prev
		} else {
			prev.cancel()
		}
		prev.mu.Unlock()
	}
	if job == nil {
		ctx, cancel := context.WithCancel(context.WithValue(e.ctx, sizeScanKey{}, true))
		job = &largeJob{ctx: ctx, cancel: cancel, roots: paths, skip: skip, notices: &rootIndex{dirty: make(chan watchNotice, 1)}, dirs: map[string]*sizeDir{}, revision: 1}
		e.workers.Add(1)
		go func() { defer e.workers.Done(); job.run(filepath.Join(filepath.Dir(e.indexPath), "sizes.db"), refresh) }()
	}
	s := &largeSession{owner: owner, id: token(), request: request, job: job, issued: map[string]Hit{}}
	e.large = s
	return s.id, nil
}
func (e *Engine) largeSession(owner, id string) (*largeSession, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if owner == "" || id == "" || e.closed || e.large == nil || e.large.owner != owner || e.large.id != id {
		return nil, ErrExpired
	}
	return e.large, nil
}
func (e *Engine) StopLarge(owner, id string) error {
	s, err := e.largeSession(owner, id)
	if err != nil {
		return err
	}
	j := s.job
	j.mu.Lock()
	if !j.complete {
		j.cancel()
		j.stopped = true
		j.complete = true
		j.revision++
	}
	j.mu.Unlock()
	return nil
}
func (e *Engine) ResolveLarge(owner, id string) (Hit, error) {
	key, _, ok := strings.Cut(id, ":")
	if !ok {
		return Hit{}, ErrExpired
	}
	s, err := e.largeSession(owner, key)
	if err != nil {
		return Hit{}, err
	}
	s.mu.Lock()
	hit, ok := s.issued[id]
	s.mu.Unlock()
	if !ok {
		return Hit{}, ErrExpired
	}
	actual, err := filepath.EvalSymlinks(hit.Path)
	if err != nil {
		return Hit{}, err
	}
	if !sameSizePath(hit.Path, actual) {
		return Hit{}, errors.New("文件路径已变化，无法操作此项目")
	}
	return hit, nil
}

var sizeCategories = func() map[string]string {
	out := map[string]string{}
	for category, extensions := range map[string]string{
		"video":    "mp4 mov avi mkv webm m4v flv mpg mpeg ts mts m2ts wmv 3gp rmvb vob",
		"audio":    "mp3 wav aac flac m4a aiff ape ogg opus wma alac",
		"image":    "jpg jpeg png gif bmp webp svg heif heic tiff tif avif raw cr2 nef dng psd",
		"archive":  "zip 7z rar tar gz bz2 xz tgz zst iso dmg cab lz4",
		"document": "pdf doc docx txt md csv xls xlsx ppt pptx rtf odt ods pages numbers keynote key epub log",
	} {
		for _, ext := range strings.Fields(extensions) {
			out["."+ext] = category
		}
	}
	return out
}()

func sizeCategory(name string) string {
	if c := sizeCategories[strings.ToLower(filepath.Ext(name))]; c != "" {
		return c
	}
	return "other"
}
func sizeOrder(a, b sizeFile) int {
	if n := cmp.Compare(b.Bytes, a.Bytes); n != 0 {
		return n
	}
	return cmp.Compare(a.Name, b.Name)
}
func (f LargeFilter) matches(file *sizeFile) bool {
	return (f.Max == 0 || file.Bytes <= f.Max) && (f.Hidden || !file.Hidden) && (f.Category == "" || sizeCategory(file.Name) == f.Category)
}
func (v *largeView) collect(dirs []*sizeDir) {
	for _, d := range dirs {
		if d.hidden && !v.filter.Hidden {
			continue
		}
		for _, block := range d.blocks {
			first := -1
			for i := range block {
				file := &block[i]
				if file.Bytes < v.filter.Min {
					break
				}
				if !v.filter.matches(file) {
					continue
				}
				if first < 0 {
					first = i
				}
				v.total++
				v.bytes += file.Bytes
			}
			if first >= 0 {
				v.runs = append(v.runs, runCursor{d, block[first:]})
			}
		}
	}
	heap.Init(&v.runs)
}
func (v *largeView) loadThrough(end int) {
	for len(v.refs) < end && len(v.runs) > 0 {
		top := &v.runs[0]
		v.refs = append(v.refs, sizeRef{top.dir, &top.files[0]})
		top.files = top.files[1:]
		for len(top.files) > 0 && top.files[0].Bytes >= v.filter.Min && !v.filter.matches(&top.files[0]) {
			top.files = top.files[1:]
		}
		if len(top.files) == 0 || top.files[0].Bytes < v.filter.Min {
			heap.Pop(&v.runs)
		} else {
			heap.Fix(&v.runs, 0)
		}
	}
}
func (e *Engine) LargeResults(owner, id string, f LargeFilter, offset int, known uint64) (LargePage, error) {
	var p LargePage
	if offset < 0 || f.Min < 0 || f.Max < 0 || f.Max != 0 && f.Max < f.Min {
		return p, errors.New("文件大小范围无效")
	}
	s, err := e.largeSession(owner, id)
	if err != nil {
		return p, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.job
	j.mu.Lock()
	p = LargePage{Scanned: j.scanned.Load(), Complete: j.complete, Stopped: j.stopped, Issues: j.issues, Error: j.problem, Cached: j.preview != nil, Revision: j.revision}
	// Freeze completed queries, including later pages, across watcher updates.
	v := s.view
	rebuild := v == nil || v.filter != f || v.revision != p.Revision
	var dirs []*sizeDir
	if rebuild {
		dirs = make([]*sizeDir, 0, len(j.dirs))
		for _, d := range j.dirs {
			dirs = append(dirs, d)
		}
		for path, d := range j.preview {
			if j.dirs[path] == nil {
				dirs = append(dirs, d)
			}
		}
	}
	j.mu.Unlock()
	if rebuild {
		v = &largeView{filter: f, revision: p.Revision, runs: make(sizeRuns, 0, min(len(dirs), 4096))}
		v.collect(dirs)
		s.view = v
	}
	p.Total = v.total
	p.Bytes = v.bytes
	if known == p.Revision && offset == 0 && !rebuild {
		return p, nil
	}
	if offset > p.Total || offset > len(v.refs) {
		return p, ErrExpired
	}
	v.loadThrough(min(p.Total, offset+PageSize))
	p.Items = make([]Hit, 0, min(PageSize, p.Total-offset))
	for _, r := range v.refs[offset:min(offset+PageSize, p.Total)] {
		file := r.file
		path := filepath.Join(r.dir.path, file.Name)
		key := id + ":" + rootID(path+"\x00"+strconv.FormatUint(file.Object, 10))
		hit := Hit{ID: key, Path: path, Name: file.Name, Kind: "file", ObjectID: objectText(file.Object), Volume: r.dir.volume, Size: &file.Bytes, Modified: file.Modified}
		s.issued[key] = hit
		p.Items = append(p.Items, hit)
	}
	return p, nil
}
func checkedDirectory(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || reparse(info) {
		return nil, errors.New("不能扫描链接或非目录")
	}
	return info, nil
}
