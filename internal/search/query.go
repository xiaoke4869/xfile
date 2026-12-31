package search

import (
	"container/heap"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type rootView struct {
	ID, Path string
	Tree     *tree
	Partial  bool
}
type hitRef struct {
	Node uint32
	Root uint32
}
type session struct {
	mu         sync.Mutex
	id, owner  string
	request    uint64
	generation uint64
	views      []rootView
	refs       []hitRef
	done       bool
	partial    bool
	err        string
	cancel     context.CancelFunc
}
type ownerState struct {
	request   uint64
	cancelled uint64
	current   *session
}
type searchItem struct {
	root, offset int
	node         uint32
	name         string
}
type searchHeap []searchItem

func (h searchHeap) Len() int { return len(h) }
func (h searchHeap) Less(i, j int) bool {
	if h[i].name != h[j].name {
		return h[i].name < h[j].name
	}
	if h[i].root != h[j].root {
		return h[i].root < h[j].root
	}
	return h[i].node < h[j].node
}
func (h searchHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *searchHeap) Push(x any)   { *h = append(*h, x.(searchItem)) }
func (h *searchHeap) Pop() any     { old := *h; n := len(old); x := old[n-1]; *h = old[:n-1]; return x }

func token() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (e *Engine) Start(owner string, request uint64, q Query) (string, error) {
	if len(q.Text) > 2048 || len(q.Extensions) > 1024 || len(q.Directory) > 32768 {
		return "", errors.New("搜索条件过长")
	}
	if q.Kind != "" && q.Kind != "file" && q.Kind != "directory" && q.Kind != "link" {
		return "", errors.New("搜索类型无效")
	}
	if q.Directory != "" && !filepath.IsAbs(q.Directory) {
		return "", errors.New("搜索目录必须为绝对路径")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return "", ErrCancelled
	}
	if q.RootID != "" {
		found := false
		for _, r := range e.roots {
			if r.ID == q.RootID {
				found = true
				break
			}
		}
		if !found {
			return "", errors.New("索引范围不存在，请调整搜索范围")
		}
	}
	o := e.owners[owner]
	if o == nil {
		if len(e.owners) >= 2 {
			return "", errors.New("搜索窗口数量已达上限")
		}
		o = &ownerState{}
		e.owners[owner] = o
	}
	if request == 0 || request <= o.request || request <= o.cancelled {
		return "", ErrCancelled
	}
	o.request = request
	if o.current != nil {
		o.current.cancel()
	}
	ctx, cancel := context.WithCancel(e.ctx)
	s := &session{id: token(), owner: owner, request: request, generation: e.generation, cancel: cancel}
	for _, r := range e.roots {
		if q.RootID != "" && q.RootID != r.ID {
			continue
		}
		if r.status != "ready" {
			s.partial = true
		}
		if r.data != nil && r.available {
			s.views = append(s.views, rootView{r.ID, r.Path, r.data, r.status != "ready"})
		}
	}
	o.current = s
	go e.runSearch(ctx, s, q)
	return s.id, nil
}

func (e *Engine) runSearch(ctx context.Context, s *session, q Query) {
	words := strings.Fields(folded(q.Text))
	patterns := make(map[string]*regexp.Regexp)
	var mask uint64
	for _, word := range words {
		if strings.ContainsAny(word, "*?") {
			// Quote all other syntax and compile once per query. Dot matches a
			// Unicode rune (including newline); anchors apply to the whole name.
			pattern := regexp.QuoteMeta(word)
			pattern = strings.ReplaceAll(pattern, `\*`, `.*`)
			pattern = strings.ReplaceAll(pattern, `\?`, `.`)
			patterns[word] = regexp.MustCompile(`\A(?s:` + pattern + `)\z`)
			for _, literal := range strings.FieldsFunc(word, func(r rune) bool { return r == '*' || r == '?' }) {
				mask |= nameMask(literal)
			}
		} else {
			mask |= nameMask(word)
		}
	}
	exts := map[string]bool{}
	for _, x := range strings.FieldsFunc(folded(q.Extensions), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '，' }) {
		exts[strings.TrimPrefix(x, ".")] = true
	}
	defer func() { s.mu.Lock(); s.done = true; s.mu.Unlock(); e.signal() }()
	if len(words) == 0 {
		return
	}
	h := searchHeap{}
	for r, v := range s.views {
		if len(v.Tree.Order) > 0 {
			n := v.Tree.Order[0]
			heap.Push(&h, searchItem{root: r, node: n, name: v.Tree.Nodes[n].Fold})
		}
	}
	// Immutable trees already carry inherited hidden/blocked flags. Only an
	// explicit subtree filter needs a per-query parent pass.
	scoped := make([][]bool, len(s.views))
	if q.Directory != "" {
		for r, v := range s.views {
			nodes := v.Tree.Nodes
			scoped[r] = make([]bool, len(nodes))
			scoped[r][0] = within(q.Directory, v.Path)
			for i := 1; i < len(nodes); i++ {
				if err := cancelled(ctx, i); err != nil {
					return
				}
				n := nodes[i]
				scoped[r][i] = scoped[r][n.Parent]
				if !scoped[r][i] && n.Flags&(flagDir|flagLink) == flagDir {
					scoped[r][i] = within(q.Directory, v.Tree.path(v.Path, uint32(i)))
				}
			}
		}
	}
	batch := make([]hitRef, 0, 256)
	flush := func() bool {
		if len(batch) == 0 {
			return true
		}
		s.mu.Lock()
		if (len(s.refs)+len(batch))*8 > maxSessionBytes {
			s.err = "匹配结果超过缓存预算，请缩小范围或增加关键词"
			s.mu.Unlock()
			return false
		}
		if cap(s.refs) < len(s.refs)+len(batch) {
			capacity := min(maxSessionBytes/8, max(len(s.refs)+len(batch), max(256, cap(s.refs)*2)))
			next := make([]hitRef, len(s.refs), capacity)
			copy(next, s.refs)
			s.refs = next
		}
		s.refs = append(s.refs, batch...)
		first := len(s.refs) == len(batch)
		s.mu.Unlock()
		batch = batch[:0]
		if first {
			e.signal()
		}
		return true
	}
	for scanned := 0; len(h) > 0; scanned++ {
		if err := cancelled(ctx, scanned); err != nil {
			return
		}
		item := &h[0]
		v := &s.views[item.root]
		n := &v.Tree.Nodes[item.node]
		match := n.Mask&mask == mask && n.Flags&flagBlocked == 0 && (q.Hidden || n.Flags&flagHidden == 0) && (scoped[item.root] == nil || scoped[item.root][item.node]) && (q.Kind == "" || kind(*n) == q.Kind)
		if match {
			for _, w := range words {
				matched := false
				if pattern := patterns[w]; pattern != nil {
					matched = pattern.MatchString(n.Fold)
				} else {
					matched = nameContains(n.Fold, w)
				}
				if !matched {
					match = false
					break
				}
			}
		}
		if match && len(exts) > 0 {
			match = n.Flags&(flagDir|flagLink) == 0 && exts[strings.TrimPrefix(filepath.Ext(n.Fold), ".")]
		}
		if match {
			batch = append(batch, hitRef{Node: item.node, Root: uint32(item.root)})
			if len(batch) == cap(batch) && !flush() {
				return
			}
		}
		item.offset++
		if item.offset < len(v.Tree.Order) {
			item.node = v.Tree.Order[item.offset]
			item.name = v.Tree.Nodes[item.node].Fold
			if len(h) > 1 {
				heap.Fix(&h, 0)
			}
		} else {
			heap.Pop(&h)
		}
	}
	flush()
}

// The short-needle SIMD path in strings.Index is particularly expensive on
// translated macOS amd64 (measured in BenchmarkNameMatch). IndexByte plus exact
// byte equality preserves Unicode-normalized substring semantics on all hosts.
func nameContains(name, word string) bool {
	if len(word) == 0 {
		return true
	}
	for offset := 0; offset <= len(name)-len(word); {
		i := strings.IndexByte(name[offset:len(name)-len(word)+1], word[0])
		if i < 0 {
			return false
		}
		offset += i
		if name[offset:offset+len(word)] == word {
			return true
		}
		offset++
	}
	return false
}

func (e *Engine) Page(owner, id, cursor string, limit int) (Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.owners[owner]
	if o == nil || o.current == nil || o.current.id != id {
		return Page{}, ErrExpired
	}
	s := o.current
	if s.request <= o.cancelled {
		return Page{}, ErrCancelled
	}
	if limit <= 0 || limit > PageSize {
		limit = PageSize
	}
	offset := 0
	if cursor != "" {
		parts := strings.Split(cursor, ":")
		if len(parts) != 2 || parts[0] != id {
			return Page{}, ErrExpired
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil || n < 0 {
			return Page{}, ErrExpired
		}
		offset = n
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if offset > len(s.refs) {
		return Page{}, ErrExpired
	}
	end := min(offset+limit, len(s.refs))
	p := Page{Session: id, Generation: strconv.FormatUint(s.generation, 10), Items: make([]Hit, 0, end-offset), Total: len(s.refs), Complete: s.done && s.err == "", Partial: s.partial, Error: s.err, Pending: !s.done && end-offset < limit}
	for _, ref := range s.refs[offset:end] {
		v := s.views[ref.Root]
		n := v.Tree.Nodes[ref.Node]
		p.Items = append(p.Items, Hit{ID: fmt.Sprintf("%s:%s:%d", s.id, v.ID, ref.Node), Path: v.Tree.path(v.Path, ref.Node), Name: n.Name, Kind: kind(n), RootID: v.ID, ObjectID: strconv.FormatUint(n.Object, 10)})
	}
	if end < len(s.refs) || !s.done {
		p.Cursor = id + ":" + strconv.Itoa(end)
	}
	return p, nil
}

func (e *Engine) Cancel(owner string, request uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.owners[owner]
	if o == nil {
		if len(e.owners) < 2 {
			e.owners[owner] = &ownerState{cancelled: request}
		}
		return
	}
	if request > o.cancelled {
		o.cancelled = request
	}
	if o.current != nil && o.current.request <= request {
		o.current.cancel()
		o.current = nil
	}
}
func (e *Engine) CloseOwner(owner string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.large; s != nil && s.owner == owner {
		s.job.mu.Lock()
		if !s.job.complete || !s.job.monitored {
			s.job.cancel()
			e.large = nil
		} else {
			e.large = &largeSession{job: s.job}
		}
		s.job.mu.Unlock()
	}
	if o := e.owners[owner]; o != nil {
		if o.current != nil {
			o.current.cancel()
		}
		delete(e.owners, owner)
	}
}

// Resolve uses the caller's fixed search snapshot, independently of live index
// updates. Paths supplied by a WebView are never treated as authority.
func (e *Engine) Resolve(owner, id string) (Hit, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.owners[owner]
	if o == nil || o.current == nil {
		return Hit{}, ErrExpired
	}
	s := o.current
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[0] != s.id {
		return Hit{}, ErrExpired
	}
	nid, err := strconv.ParseUint(parts[2], 10, 32)
	if err != nil || nid == 0 {
		return Hit{}, ErrExpired
	}
	for _, v := range s.views {
		if v.ID != parts[1] || int(nid) >= len(v.Tree.Nodes) {
			continue
		}
		s.mu.Lock()
		found := false
		for _, ref := range s.refs {
			if s.views[ref.Root].ID == v.ID && ref.Node == uint32(nid) {
				found = true
				break
			}
		}
		s.mu.Unlock()
		if !found {
			return Hit{}, ErrExpired
		}
		n := v.Tree.Nodes[nid]
		return Hit{ID: id, Path: v.Tree.path(v.Path, uint32(nid)), Name: n.Name, Kind: kind(n), RootID: v.ID, ObjectID: strconv.FormatUint(n.Object, 10), Volume: v.Tree.Volume}, nil
	}
	return Hit{}, ErrExpired
}
