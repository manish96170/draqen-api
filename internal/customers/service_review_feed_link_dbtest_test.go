//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func (r *rig) linkEvent(t *testing.T, cust, typ string, project uuid.UUID, at string) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_events (id, workspace_id, customer_id, event_type, actor_type, payload, created_at) VALUES (gen_random_uuid(), ':WS:', '`+cust+`', '`+typ+
		`', 'user', '{"customer_id":"`+cust+`","project_id":"`+project.String()+`"}', timestamptz '`+at+`')`)
}

// P1-2: customer.project_linked / unlinked name a project, so the feed shows them only to an actor who may read that project (the decision of the linked-project
// list), whatever customer.read allows. The suppression happens after the keyset selection: the cursor is the last raw row, so a page can be short but no
// event is skipped or repeated for an actor who may see it. Contact and note families need only customer.read (their payload names no project).
func TestActivitySuppressesProjectLinkEventsOfUnreadableProjects(t *testing.T) {
	r := newRig(t, "p2feed", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	id := c.ID().String()
	open, secret := r.project(t, "Open", ""), r.project(t, "Secret", "")
	r.owner(t, `UPDATE projects SET visibility = 'internal' WHERE id = '`+open.String()+`'`)
	r.linkEvent(t, id, "customer.project_linked", open, "2026-12-01 01:00:00+00")
	r.linkEvent(t, id, "customer.project_linked", uuid.New(), "2026-12-01 02:00:00+00") // a project that does not exist for the actor
	r.linkEvent(t, id, "customer.project_unlinked", uuid.New(), "2026-12-01 03:00:00+00")
	r.typed(t, id, "customer.contact_added", `{"contact":{"email":"a@example.test"}}`)
	_ = secret
	walk := func(tag string, first int) (types []string) {
		after := ""
		for i := 0; i < 20; i++ {
			p, err := r.svc.Activity(r.ctx, r.actor(tag), customers.ActivityQuery{Ref: c.Slug(), First: first, After: after})
			if err != nil {
				t.Fatalf("%s: %v", tag, err)
			}
			for _, n := range p.Nodes {
				types = append(types, n.Type)
			}
			if !p.PageInfo.HasNextPage {
				return types
			}
			after = *p.PageInfo.EndCursor
		}
		t.Fatal("no end")
		return nil
	}
	for _, first := range []int{1, 2, 50} {
		got := walk("viewer", first) // no project.read: no link event at all, the contact event stays
		if len(got) != 1 || got[0] != "customer.contact_added" {
			t.Errorf("viewer first=%d: %v", first, got)
		}
		got = walk("projreader", first) // project.read: only the link of a project that exists and is readable
		links := 0
		for _, ty := range got {
			if ty == "customer.project_linked" || ty == "customer.project_unlinked" {
				links++
			}
		}
		if links != 1 {
			t.Errorf("projreader first=%d sees %d link events, want 1 (the readable project): %v", first, links, got)
		}
	}
}
