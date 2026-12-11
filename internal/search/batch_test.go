package search

import (
	"fmt"
	"testing"
)

func TestThousandResultBatchesKeepCursorOrder(t *testing.T) {
	tr := &tree{Nodes: []node{{Name: "root", Flags: flagDir}}}
	for i := 0; i < 2505; i++ {
		name := fmt.Sprintf("item-%04d.txt", i)
		tr.Nodes = append(tr.Nodes, node{Name: name, Fold: name, Mask: nameMask(name)})
		tr.Order = append(tr.Order, uint32(i+1))
	}
	e := testEngine(t, t.TempDir(), tr)
	first := allResults(t, e, 1, Query{Text: "item"})
	cursor := ""
	count := 0
	for _, want := range []int{1000, 1000, 505} {
		page, err := e.Page("test", first.Session, cursor, 1000)
		if err != nil || len(page.Items) != want {
			t.Fatalf("batch size %d: %d %v", want, len(page.Items), err)
		}
		for _, hit := range page.Items {
			if hit.Name != fmt.Sprintf("item-%04d.txt", count) {
				t.Fatalf("out of order or duplicate at %d: %s", count, hit.Name)
			}
			count++
		}
		cursor = page.Cursor
	}
	if cursor != "" || count != 2505 {
		t.Fatalf("incomplete results: %d %q", count, cursor)
	}
}
