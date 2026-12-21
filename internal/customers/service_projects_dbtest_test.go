//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestLinkListUnlinkProjects(t *testing.T) {
	r, c := newNotesRig(t, "plink")
	p1, p2 := r.project(t, "Alpha", ""), r.project(t, "Beta", "")
	l, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: p1})
	if err != nil || l.ProjectID != p1 || l.Name != "Alpha" {
		t.Fatal(err, l)
	}
	if _, err = r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: p1}); code(err) != customers.CodeProjectLinked {
		t.Errorf("second link: %v", err)
	}
	if _, err = r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.ID().String(), ProjectID: p2}); err != nil {
		t.Fatal(err)
	}
	lst, err := r.svc.ListProjects(r.ctx, r.actor("reader"), c.Slug())
	if err != nil || len(lst.Nodes) != 2 || lst.Nodes[0].ProjectID != p2 {
		t.Fatal(err, lst)
	}
	raw, _ := json.Marshal(lst.Nodes[0])
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || len(m) != 4 {
		t.Errorf("link keys %s", raw)
	}
	if err = r.svc.UnlinkProject(r.ctx, r.actor("all"), c.Slug(), p1); err != nil {
		t.Fatal(err)
	}
	if err = r.svc.UnlinkProject(r.ctx, r.actor("all"), c.Slug(), p1); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("second unlink: %v", err)
	}
	lst, _ = r.svc.ListProjects(r.ctx, r.actor("reader"), c.Slug())
	if len(lst.Nodes) != 1 {
		t.Errorf("after unlink %d", len(lst.Nodes))
	}
	empty, _ := r.svc.ListProjects(r.ctx, r.actor("reader"), r.create(t, "all", customers.CreateInput{Name: "Zed"}).Slug())
	if b, _ := json.Marshal(empty); string(b) != `{"nodes":[]}` {
		t.Errorf("empty list %s", b)
	}
}

func TestLinkAuthorizationAndIdentical404(t *testing.T) {
	r, c := newNotesRig(t, "pauth")
	p := r.project(t, "Alpha", "")
	gone := r.project(t, "Gone", "deleted_at=now()")
	forb, nf := string(apperr.CodeForbidden), string(apperr.CodeNotFound)
	link := func(tag string, id uuid.UUID) error {
		_, err := r.svc.LinkProject(r.ctx, r.actor(tag), customers.LinkInput{Ref: c.Slug(), ProjectID: id})
		return err
	}
	if code(link("reader", p)) != forb || code(link("nogrant", p)) != forb {
		t.Error("link without customer.edit must be 403")
	}
	e1, e2, e3 := link("all", gone), link("all", uuid.New()), link("noproj", p)
	for _, e := range []error{e1, e2, e3} {
		if code(e) != nf {
			t.Fatalf("want 404: %v", e)
		}
	}
	if problem(t, e1) != problem(t, e2) || problem(t, e1) != problem(t, e3) {
		t.Error("deleted, missing and unreadable projects differ")
	}
	if code(r.svc.UnlinkProject(r.ctx, r.actor("reader"), c.Slug(), p)) != forb {
		t.Error("unlink without customer.edit")
	}
	if _, err := r.svc.ListProjects(r.ctx, r.actor("nogrant"), c.Slug()); code(err) != forb {
		t.Errorf("list without read: %v", err)
	}
	if _, err := r.svc.ListProjects(r.ctx, r.actor("custmem"), c.Slug()); code(err) != forb {
		t.Errorf("customer-type list: %v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customer_projects`); n != 0 {
		t.Errorf("%d links written by refused calls", n)
	}
}

func TestLinkEventsCarryNoCustomerIDLists(t *testing.T) {
	r, c := newNotesRig(t, "pev")
	p := r.project(t, "Alpha", "")
	if _, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: p}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.UnlinkProject(r.ctx, r.actor("all"), c.Slug(), p); err != nil {
		t.Fatal(err)
	}
	n := r.note(t, "all", c.Slug(), "x", false)
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("y")}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: n.ID}); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"customer.project_linked", "customer.project_unlinked", "customer.note_added", "customer.note_updated", "customer.note_deleted"} {
		evs, raws := r.envelopes(t, typ)
		if len(evs) != 1 || !evs[0].Audience.Internal || len(evs[0].Audience.Customers) != 0 || len(evs[0].Audience.Users) != 0 || evs[0].Actor.ID != r.user("all").String() {
			t.Errorf("%s: %d events %+v", typ, len(evs), evs)
		}
		if len(raws) == 1 && (strings.Contains(raws[0], "customer_ids")) && !strings.Contains(raws[0], `"customer_ids":[]`) && !strings.Contains(raws[0], `"customer_ids":null`) {
			t.Errorf("%s lists customer ids: %s", typ, raws[0])
		}
	}
}
