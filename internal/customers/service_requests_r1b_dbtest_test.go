//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// F3: the page is cut AFTER the read scope. Requests of the readable customer c1 are interleaved with requests of c2 (not readable); every page is full, the cursor
// names only a returned row and has_next_page is false at the end (never because of a hidden row).
func TestListRequestsPagesOnlyReadableRowsAndTheCursorNeverNamesOthers(t *testing.T) {
	q := newReqRigP(t, "r1e", nil, nil)
	for i := range 4 {
		q.req(t, "admin", q.c1, "mine"+itoaT(i))
		q.req(t, "admin", q.c2, "theirs"+itoaT(i))
	}
	svc := q.scopedSvc(t, "scoped", q.c1)
	var got, hidden int
	after := ""
	for page := 0; page < 10; page++ {
		res, err := svc.ListRequests(q.ctx, q.actor("scoped"), customers.RequestListQuery{First: 2, After: after})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range res.Nodes {
			got++
			if n.CustomerID != q.c1 {
				hidden++
			}
		}
		if len(res.Nodes) < 2 && res.PageInfo.HasNextPage {
			t.Fatalf("short page %d with has_next_page: a hidden row decided it", len(res.Nodes))
		}
		if !res.PageInfo.HasNextPage {
			break
		}
		if len(res.Nodes) != 2 {
			t.Fatalf("a non-final page has %d rows, want 2", len(res.Nodes))
		}
		after = *res.PageInfo.EndCursor
	}
	if got != 4 || hidden != 0 {
		t.Fatalf("read %d rows, %d of other customers", got, hidden)
	}
	if strings.Contains(after, "theirs") {
		t.Fatal("cursor")
	}
}
