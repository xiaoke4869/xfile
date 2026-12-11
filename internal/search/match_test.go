package search

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestWildcardNameQuery(t *testing.T) {
	root := t.TempDir()
	tr := &tree{Nodes: []node{{Name: "root", Flags: flagDir}}}
	// Synthetic names exercise the same semantics on Windows and macOS,
	// including symbols that one host's filesystem cannot store.
	for _, name := range []string{"2026-08-14.log", "08月14日.LOG", "2026-08-15.log", "2026-08-14.log.bak", ".log", "a.log", "财.log", "财务.log", "😀.log", "a\nb.log", "report[1]+(ok).log", "report1+ok.log", "Cafe\u0301.log", `back\slash.log`, "plain", "快手财务明细.xlsx", "明细-快手-财务.xlsx", "快手财务.xlsx"} {
		tr.Nodes = append(tr.Nodes, node{Name: name, Fold: folded(name), Mask: nameMask(folded(name))})
	}
	tr.Nodes = append(tr.Nodes,
		node{Name: "hidden-08-14.log", Flags: flagHidden},
		node{Name: "blocked-08-14.log", Flags: flagBlocked},
		node{Name: "folder-08-14.log", Flags: flagDir},
		node{Name: "link-08-14.log", Flags: flagLink},
	)
	folder := uint32(len(tr.Nodes))
	tr.Nodes = append(tr.Nodes, node{Name: "08-14", Flags: flagDir}, node{Name: "2026.log", Parent: folder})
	for i := 1; i < len(tr.Nodes); i++ {
		n := &tr.Nodes[i]
		n.Fold, n.Mask = folded(n.Name), nameMask(folded(n.Name))
		tr.Order = append(tr.Order, uint32(i))
	}
	sort.Slice(tr.Order, func(i, j int) bool { return tr.Nodes[tr.Order[i]].Fold < tr.Nodes[tr.Order[j]].Fold })
	e := testEngine(t, root, tr)
	for i, check := range []struct {
		query Query
		want  []string
	}{
		{Query{Text: "*.log 08 14", Kind: "file"}, []string{"2026-08-14.log", "08月14日.LOG"}},
		{Query{Text: "14 08 *.LOG", Kind: "file"}, []string{"2026-08-14.log", "08月14日.LOG"}},
		{Query{Text: "*.log 08 14", Extensions: "log"}, []string{"2026-08-14.log", "08月14日.LOG"}},
		{Query{Text: "*.log 08 14", Kind: "file", Hidden: true}, []string{"2026-08-14.log", "08月14日.LOG", "hidden-08-14.log"}},
		{Query{Text: "*.log 08 14", Kind: "directory"}, []string{"folder-08-14.log"}},
		{Query{Text: "*.log 08 14", Kind: "link"}, []string{"link-08-14.log"}},
		{Query{Text: "*.log 08 14", Directory: filepath.Join(root, "08-14")}, nil},
		{Query{Text: "*.log", Directory: filepath.Join(root, "08-14")}, []string{"2026.log"}},
		{Query{Text: "*.log 08 14", Extensions: "txt"}, nil},
		{Query{Text: "*.log", Kind: "file", Extensions: "LOG", Directory: filepath.Join(root, "missing")}, nil},
		{Query{Text: "?.log"}, []string{"a.log", "财.log", "😀.log"}},
		{Query{Text: "??.log"}, []string{"财务.log"}},
		{Query{Text: "*财?.log"}, []string{"财务.log"}},
		{Query{Text: "a*log"}, []string{"a.log", "a\nb.log"}},
		{Query{Text: "2026*.log 14"}, []string{"2026-08-14.log"}},
		{Query{Text: "2026*08*14*.log"}, []string{"2026-08-14.log"}},
		{Query{Text: "**.log 08 14", Kind: "file"}, []string{"2026-08-14.log", "08月14日.LOG"}},
		{Query{Text: "?2026-08-14.log"}, nil},
		{Query{Text: "*14.log?"}, nil},
		{Query{Text: "*14.log", Extensions: "log"}, []string{"2026-08-14.log"}},
		{Query{Text: "report[1]+(ok).*"}, []string{"report[1]+(ok).log"}},
		{Query{Text: "report[?]+(ok).*"}, []string{"report[1]+(ok).log"}},
		{Query{Text: `back\*.log`}, []string{`back\slash.log`}},
		{Query{Text: "CAFÉ.*"}, []string{"Cafe\u0301.log"}},
		{Query{Text: "CAF?.log"}, []string{"Cafe\u0301.log"}},
		{Query{Text: "快手 财务 明细"}, []string{"快手财务明细.xlsx", "明细-快手-财务.xlsx"}},
		{Query{Text: "*.xlsx 快手 财务 明细"}, []string{"快手财务明细.xlsx", "明细-快手-财务.xlsx"}},
	} {
		t.Run(fmt.Sprintf("%d/%s", i, check.query.Text), func(t *testing.T) {
			page := allResults(t, e, uint64(i+1), check.query)
			var got []string
			for _, hit := range page.Items {
				got = append(got, hit.Name)
			}
			sort.Strings(got)
			sort.Strings(check.want)
			if page.Error != "" || page.Total != len(check.want) || !reflect.DeepEqual(got, check.want) {
				t.Fatalf("query %+v: got %q, want %q, error %s", check.query, got, check.want, page.Error)
			}
		})
	}
	for i, query := range []string{"*", "**", "*.*", "plain*"} {
		ss := &session{views: []rootView{{ID: "root", Path: root, Tree: tr}}}
		e.runSearch(context.Background(), ss, Query{Text: query})
		want := len(tr.Order) - 2 // Hidden and blocked entries are excluded.
		if query == "*.*" {
			want -= 2 // Plain name and directory without a dot.
		} else if query == "plain*" {
			want = 1 // Star also matches zero characters.
		}
		if len(ss.refs) != want {
			t.Fatalf("case %d %q: got %d want %d", i, query, len(ss.refs), want)
		}
	}
}

func TestWildcardQueryPagination(t *testing.T) {
	tr := &tree{Nodes: []node{{Name: "root", Flags: flagDir}}}
	for i := 0; i < 450; i++ {
		name := fmt.Sprintf("2026-08-14-%03d.log", i)
		tr.Nodes = append(tr.Nodes, node{Name: name, Fold: name, Mask: nameMask(name)})
		tr.Order = append(tr.Order, uint32(i+1))
	}
	e := testEngine(t, t.TempDir(), tr)
	first := allResults(t, e, 1, Query{Text: "*.log 08 14"})
	items, page := append([]Hit{}, first.Items...), first
	for page.Cursor != "" {
		var err error
		page, err = e.Page("test", first.Session, page.Cursor, PageSize)
		if err != nil || len(page.Items) > PageSize || page.Total != 450 {
			t.Fatalf("wildcard page: %+v %v", page, err)
		}
		items = append(items, page.Items...)
	}
	if len(first.Items) != 200 || len(items) != 450 {
		t.Fatalf("pagination lost results: %d / %d", len(first.Items), len(items))
	}
	for i, hit := range items {
		if hit.Name != fmt.Sprintf("2026-08-14-%03d.log", i) {
			t.Fatalf("wildcard ordering at %d: %+v", i, hit)
		}
	}
}

func BenchmarkNameMatch(b *testing.B) {
	for _, query := range []string{"report", "不存在", "file", "file-000", "f"} {
		b.Run(query+"/stdlib", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = strings.Contains("file-0000123-report.txt", query)
			}
		})
		b.Run(query+"/bytes", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = nameContains("file-0000123-report.txt", query)
			}
		})
	}
}
func FuzzNameMatch(f *testing.F) {
	f.Add("中文 Café.txt", "文")
	f.Add("abcabc", "bc")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, name, word string) {
		if nameContains(name, word) != strings.Contains(name, word) {
			t.Fatal("substring mismatch")
		}
		if strings.Contains(name, word) && nameMask(name)&nameMask(word) != nameMask(word) {
			t.Fatal("mask rejected a true match")
		}
	})
}
