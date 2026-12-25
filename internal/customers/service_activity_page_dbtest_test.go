//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// M4 paging: request rows are filtered inside the refill, so a viewer never sees a short or empty page with has_next_page, and the cursor never skips or repeats.
func TestActivityRefillHidesRequestRowsAtPageBoundaries(t *testing.T) {
	r := newRig(t, "actfill", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	id := c.ID().String()
	r.owner(t, `DELETE FROM customer_events WHERE customer_id = '`+id+`'`)
	// oldest first inserts; the feed is newest first: 3 visible, 4 hidden, 2 visible, 6 hidden
	for i := 0; i < 3; i++ {
		r.typed(t, id, "customer.note_added", `{"note":{"body":{"text":"a"}}}`)
	}
	for i := 0; i < 4; i++ {
		r.typed(t, id, "customer_request.created", `{"request":{}}`)
	}
	for i := 0; i < 2; i++ {
		r.typed(t, id, "customer.note_added", `{"note":{"body":{"text":"b"}}}`)
	}
	for i := 0; i < 6; i++ {
		r.typed(t, id, "customer_request.updated", `{"request":{}}`)
	}
	walk := func(tag string, first int) (ids []string, pages int) {
		after := ""
		for i := 0; i < 30; i++ {
			p, err := r.svc.Activity(r.ctx, r.actor(tag), customers.ActivityQuery{Ref: c.Slug(), First: first, After: after})
			if err != nil {
				t.Fatal(err)
			}
			pages++
			for _, n := range p.Nodes {
				if strings.HasPrefix(n.Type, "customer_request.") && tag == "viewer" {
					t.Fatalf("%s sees a request event", tag)
				}
				ids = append(ids, n.ID.String())
			}
			if !p.PageInfo.HasNextPage {
				return ids, pages
			}
			if len(p.Nodes) != first {
				t.Fatalf("%s first=%d: a page with has_next_page holds %d nodes (reveals hidden rows)", tag, first, len(p.Nodes))
			}
			after = *p.PageInfo.EndCursor
		}
		t.Fatal("no end")
		return nil, 0
	}
	for _, first := range []int{1, 2, 3, 5, 7} {
		ids, _ := walk("viewer", first)
		seen := map[string]bool{}
		for _, x := range ids {
			if seen[x] {
				t.Fatalf("first=%d repeat", first)
			}
			seen[x] = true
		}
		if len(ids) != 5 {
			t.Fatalf("first=%d: %d visible nodes, want 5", first, len(ids))
		}
	}
	if ids, _ := walk("reqreader", 4); len(ids) != 15 {
		t.Fatalf("a request reader sees %d, want 15", len(ids))
	}
}

// An all-hidden feed is an empty page without has_next_page or a cursor.
func TestActivityAllHiddenPageRevealsNothing(t *testing.T) {
	r := newRig(t, "actallh", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	id := c.ID().String()
	r.owner(t, `DELETE FROM customer_events WHERE customer_id = '`+id+`'`)
	for i := 0; i < 8; i++ {
		r.typed(t, id, "customer_request.created", `{"request":{}}`)
	}
	p, err := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: c.Slug(), First: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes) != 0 || p.PageInfo.HasNextPage {
		t.Fatalf("%d nodes, has_next=%v", len(p.Nodes), p.PageInfo.HasNextPage)
	}
}
