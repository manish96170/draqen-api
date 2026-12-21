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

// P2: the idempotency key of a note event is derived from the stored row (note id and its stored updated_at), so a replay of the same write has the same
// key and distinct writes never collide.
func TestNoteEventKeysComeFromTheStoredRow(t *testing.T) {
	r, c := newNotesRig(t, "nkeys2")
	n := r.note(t, "all", c.Slug(), "a", false)
	addedAt := r.ownerStr(t, `SELECT (floor(extract(epoch FROM updated_at) * 1000000))::bigint::text FROM customer_notes WHERE id = $1`, n.ID)
	for _, txt := range []string{"b", "c"} {
		if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc(txt)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: n.ID}); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, typ := range []string{"customer.note_added", "customer.note_updated", "customer.note_deleted"} {
		evs, _ := r.envelopes(t, typ)
		for _, e := range evs {
			if seen[e.IK] {
				t.Errorf("key %s repeated", e.IK)
			}
			seen[e.IK] = true
		}
	}
	if len(seen) != 4 {
		t.Errorf("%d distinct keys, want 4", len(seen))
	}
	if evs, _ := r.envelopes(t, "customer.note_added"); len(evs) != 1 || evs[0].IK != "customer.note_added:"+n.ID.String()+":"+addedAt {
		t.Errorf("added key %v want stored updated_at %s", evs, addedAt)
	}
}
