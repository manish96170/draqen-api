//go:build dbtest

package customers_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (r *rig) contact(t *testing.T, cust, status string) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_contacts (id, workspace_id, customer_id, email, status) VALUES (gen_random_uuid(), ':WS:', '`+cust+`', gen_random_uuid()::text || '@example.test', '`+status+`')`)
}

func TestArchiveRestoreRoundTripAndEvents(t *testing.T) {
	r := newRig(t, "arch", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", ARRCents: ptr(int64(5000)), Currency: ptr("USD")})
	a, err := r.svc.Archive(r.ctx, r.actor("editor"), customers.LifeInput{Ref: c.Slug()})
	if err != nil {
		t.Fatal(err)
	}
	noFinancial(t, "archive by editor", a)
	if string(keys(t, a)["status"]) != `"archived"` || string(keys(t, a)["archived_at"]) == "null" || a.Version() != c.Version()+1 {
		t.Fatalf("%v", keys(t, a))
	}
	if _, err = r.svc.Archive(r.ctx, r.actor("editor"), customers.LifeInput{Ref: c.Slug()}); err != nil {
		t.Fatal(err)
	}
	l, _ := r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{})
	if len(l.Nodes) != 0 {
		t.Fatal("archived customer in the default list")
	}
	b, err := r.svc.Restore(r.ctx, r.actor("admin"), customers.LifeInput{Ref: c.Slug()})
	if err != nil || !b.Financial() || string(keys(t, b)["status"]) != `"active"` || string(keys(t, b)["archived_at"]) != "null" {
		t.Fatal(err, keys(t, b))
	}
	evs, raws := r.envelopes(t, "customer.updated")
	if len(evs) != 2 { // archive, restore (the repeated archive is a no-op)
		t.Fatalf("%d updated events", len(evs))
	}
	if !contains(raws[0], "archived_at") || contains(raws[0], "5000") {
		t.Errorf("%s", raws[0])
	}
}

func TestArchiveNeedsEditOnTheCustomerAndHidesOthersWithOne404(t *testing.T) {
	pe := map[string][]authz.Cell{"admin": u05["admin"], "viewer": {cRead}, "nogrant": {}, "scoped": {cRead}}
	r := newRig(t, "archauth", pe)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	other := r.create(t, "admin", customers.CreateInput{Name: "Other"})
	fb := string(apperr.CodeForbidden)
	for _, tag := range []string{"viewer"} {
		if _, err := r.svc.Archive(r.ctx, r.actor(tag), customers.LifeInput{Ref: c.Slug()}); code(err) != fb {
			t.Errorf("%s: %v", tag, err)
		}
	}
	if _, err := r.svc.Archive(r.ctx, r.actor("nogrant"), customers.LifeInput{Ref: "missing-x"}); code(err) != fb {
		t.Errorf("no grant on a missing id must be 403: %v", err)
	}
	r2 := newRig(t, "archscope", map[string][]authz.Cell{"admin": u05["admin"], "acct": {cRead, scoped(customers.AtomEdit, uid("c/archscope"))}})
	mine := r2.create(t, "admin", customers.CreateInput{Name: "Mine"})
	r2.owner(t, `UPDATE customers SET id = '`+uid("c/archscope").String()+`' WHERE slug = 'mine'`)
	theirs := r2.create(t, "admin", customers.CreateInput{Name: "Theirs"})
	_, e1 := r2.svc.Archive(r2.ctx, r2.actor("acct"), customers.LifeInput{Ref: theirs.Slug()})
	_, e2 := r2.svc.Archive(r2.ctx, r2.actor("acct"), customers.LifeInput{Ref: "no-such-customer"})
	if e1 == nil || e2 == nil || e1.Error() != e2.Error() || code(e1) != string(apperr.CodeNotFound) {
		t.Errorf("out of scope vs missing: %v / %v", e1, e2)
	}
	if _, err := r2.svc.Archive(r2.ctx, r2.actor("acct"), customers.LifeInput{Ref: mine.Slug()}); err != nil {
		t.Errorf("own scope: %v", err)
	}
	_ = other
}

func TestRestoreHonoursTheCustomerLimit(t *testing.T) {
	r := newRig(t, "restlim", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "One"})
	if _, err := r.svc.Archive(r.ctx, r.actor("admin"), customers.LifeInput{Ref: c.Slug()}); err != nil {
		t.Fatal(err)
	}
	r.create(t, "admin", customers.CreateInput{Name: "Two"})
	r.limit.Store(1)
	if _, err := r.svc.Restore(r.ctx, r.actor("admin"), customers.LifeInput{Ref: c.Slug()}); code(err) != string(apperr.CodeEntitlementRequired) {
		t.Fatalf("%v", err)
	}
}

func TestArchivedCustomerRefusesNewMembersByTheGuard(t *testing.T) {
	r := newRig(t, "guard", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	guard := func() error {
		return r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
			return r.svc.RequireAcceptsNew(ctx, tx, r.ws, c.ID())
		})
	}
	if err := guard(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Archive(r.ctx, r.actor("admin"), customers.LifeInput{Ref: c.Slug()}); err != nil {
		t.Fatal(err)
	}
	if err := guard(); code(err) != customers.CodeArchived {
		t.Fatalf("archived: %v", err)
	}
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE id = '`+c.ID().String()+`'`)
	if err := guard(); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}
