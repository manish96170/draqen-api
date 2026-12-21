//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P1: note create, edit and delete each write one `log` audit row with ids only (no body).
func TestNoteWritesAreAuditedWithoutTheBody(t *testing.T) {
	r, c := newNotesRig(t, "naudit")
	count := func(action string) int {
		return r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = $2 AND level = 'log'`, r.ws, action)
	}
	n := r.note(t, "all", c.Slug(), "topsecretbody", false)
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("othersecretbody")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("othersecretbody")}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: n.ID}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"customer.note_added", "customer.note_updated", "customer.note_deleted"} {
		if count(a) != 1 {
			t.Errorf("%s: %d audit rows, want 1", a, count(a))
		}
	}
	if k := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND metadata::text LIKE '%secretbody%'`, r.ws); k != 0 {
		t.Errorf("%d audit rows carry the body", k)
	}
	if k := r.ownerInt(t, `SELECT count(*) FROM audit_payloads p WHERE p.workspace_id = $1 AND p::text LIKE '%secretbody%'`, r.ws); k != 0 {
		t.Errorf("%d audit payloads carry the body", k)
	}
}
