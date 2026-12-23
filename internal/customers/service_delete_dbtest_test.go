//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestDeleteRules(t *testing.T) {
	r := newRig(t, "del", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	d := func(tag, name string) error {
		return r.svc.Delete(r.ctx, r.actor(tag), customers.DeleteInput{Ref: c.Slug(), ConfirmName: name})
	}
	if code(d("editor", "Acme")) != string(apperr.CodeForbidden) {
		t.Error("editor must not delete")
	}
	if code(d("admin", "acme")) != "confirm_name_mismatch" {
		t.Error("confirm_name is exact")
	}
	r.contact(t, c.ID().String(), "invited")
	if code(d("admin", "Acme")) != customers.CodeActiveMembers {
		t.Error("invited contact blocks")
	}
	r.owner(t, `UPDATE customer_contacts SET status = 'disabled'`)
	r.contact(t, c.ID().String(), "disabled")
	r.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id)
SELECT gen_random_uuid(), ':WS:', t.id, 1, it.id, 'x', gen_random_uuid(), 'started', 'a', '`+c.ID().String()+`' FROM teams t, issue_types it LIMIT 0`)
	if err := d("admin", "Acme"); err != nil {
		t.Fatal(err)
	}
	if got := r.ownerInt(t, `SELECT count(*) FROM customers WHERE id = $1 AND deleted_at IS NOT NULL`, c.ID()); got != 1 {
		t.Fatal("not soft deleted")
	}
	if code(d("admin", "Acme")) != string(apperr.CodeNotFound) {
		t.Error("deleted is 404")
	}
	evs, raws := r.envelopes(t, "customer.deleted")
	if len(evs) != 1 || r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE action = 'customer.deleted' AND level = 'security'`) != 1 || contains(raws[0], "Acme") {
		t.Errorf("%d %s", len(evs), raws)
	}
	if _, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: c.Slug()}); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("get after delete: %v", err)
	}
}

// A delete and a contact guard race on the customer row: the test holds the row, both wait in pg_locks, then they run one after the other.
func TestDeleteAndArchiveRaceAreSerialized(t *testing.T) {
	l := newLockRigWith(t, newRig(t, "delrace", u05))
	r := l.r
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs[0] = r.svc.Delete(deadline(t, r), r.actor("admin"), customers.DeleteInput{Ref: c.Slug(), ConfirmName: "Acme"})
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = r.svc.Archive(deadline(t, r), r.actor("admin"), customers.LifeInput{Ref: c.Slug()})
	}()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if errs[0] != nil {
		t.Fatalf("delete: %v", errs[0])
	}
	if errs[1] != nil && code(errs[1]) != string(apperr.CodeNotFound) && code(errs[1]) != string(apperr.CodeConflict) {
		t.Fatalf("archive: %v", errs[1])
	}
}
