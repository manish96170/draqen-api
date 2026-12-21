//go:build dbtest

package customers_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// R2-1: link and unlink each write two `log` audit rows in the transaction: target customer and target project (audit metadata admits no project id, a row has one target).
func TestLinkAndUnlinkAreAudited(t *testing.T) {
	r, c := newNotesRig(t, "plaudit")
	p := r.project(t, "Alpha", "")
	if _, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: p}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.UnlinkProject(r.ctx, r.actor("all"), c.Slug(), p); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"customer.project_linked", "customer.project_unlinked"} {
		if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = $2 AND level = 'log' AND target_id = $3`, r.ws, a, c.ID()); n != 1 {
			t.Errorf("%s: %d audit rows, want 1", a, n)
		}
	}
	for _, a := range []string{"customer.project_linked", "customer.project_unlinked"} {
		if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = $2 AND target_type = 'project' AND target_id = $3`, r.ws, a, p); n != 1 {
			t.Errorf("%s: %d audit rows naming the project, want 1 (the customer row and the project row together say which relationship changed)", a, n)
		}
	}
	if err := r.svc.UnlinkProject(r.ctx, r.actor("all"), c.Slug(), p); code(err) != string(apperr.CodeNotFound) {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action LIKE 'customer.project_%'`, r.ws); n != 4 {
		t.Errorf("a refused unlink wrote an audit row: %d", n)
	}
}

// R2-2: a broad allow with an own_only DENY: the author's own notes are denied, other authors' notes stay allowed (the author is supplied as the creator
// and the note has no assignee, so the condition is decided, not unknown).
func TestOwnOnlyDenyIsDecidedForOwnAndForeignNotes(t *testing.T) {
	deny := cell(customers.AtomNoteManage)
	deny.ID, deny.Effect, deny.Conds = uuid.New(), "deny", []authz.Cond{{Op: "own_only"}}
	pe := map[string][]authz.Cell{"all": {cRead, cEdit, cNew, nManage, pRead}, "nodeny": {cRead, nManage, deny, pRead}}
	r := newRig(t, "owndeny", pe)
	c := r.create(t, "all", customers.CreateInput{Name: "Acme"})
	foreign := r.note(t, "all", c.Slug(), "theirs", false)
	own, err := r.svc.CreateNote(r.ctx, r.actor("nodeny"), customers.NoteCreate{Ref: c.Slug(), Body: doc("mine")})
	if code(err) != string(apperr.CodeForbidden) {
		own = customers.Note{}
		t.Logf("create by an actor whose own notes are denied: %v", err)
	}
	if _, err = r.svc.UpdateNote(r.ctx, r.actor("nodeny"), customers.NoteUpdate{Ref: c.Slug(), NoteID: foreign.ID, Body: doc("edited")}); err != nil {
		t.Errorf("foreign note must stay allowed: %v", err)
	}
	mine := r.noteAs(t, "nodeny", c.Slug())
	if _, err = r.svc.UpdateNote(r.ctx, r.actor("nodeny"), customers.NoteUpdate{Ref: c.Slug(), NoteID: mine, Body: doc("x")}); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("own note must be denied: %v", err)
	}
	_ = own
}

// noteAs inserts a note authored by tag as the schema owner (the service refuses the author's own notes in this persona).
func (r *rig) noteAs(t *testing.T, tag, ref string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	r.owner(t, `INSERT INTO customer_notes (id, workspace_id, customer_id, author_id, body_json, body_text) SELECT '`+id.String()+`', ':WS:', id, '`+r.user(tag).String()+`', '{"type":"doc"}', 'm' FROM customers WHERE slug = '`+ref+`'`)
	return id
}

func pageIDs(t *testing.T, r *rig, ref, after string, n int) (ids []uuid.UUID, next string, more bool) {
	t.Helper()
	pg, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: ref, First: n, After: after})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range pg.Nodes {
		ids = append(ids, x.ID)
	}
	if pg.PageInfo.EndCursor != nil {
		next = *pg.PageInfo.EndCursor
	}
	return ids, next, pg.PageInfo.HasNextPage
}

// R2-3 (documented semantics of noteCursor, not a snapshot): with an unchanged pin state a sequence returns every note once; unpinning the boundary note
// repeats it on a later page; pinning a not-yet-seen note moves it above the boundary so the rest of the sequence skips it; a fresh listing always has
// every live note exactly once.
func TestNoteCursorSemanticsUnderPinChanges(t *testing.T) {
	walk := func(r *rig, ref string, first []uuid.UUID, tok string, more bool) map[uuid.UUID]int {
		seen := map[uuid.UUID]int{}
		for _, id := range first {
			seen[id]++
		}
		for more {
			var ids []uuid.UUID
			ids, tok, more = pageIDs(t, r, ref, tok, 2)
			for _, id := range ids {
				seen[id]++
			}
		}
		return seen
	}
	setup := func(tag string, pinned int) (*rig, customers.View, []uuid.UUID) {
		r, c := newNotesRig(t, tag)
		var all []uuid.UUID
		for i := 0; i < 6; i++ {
			all = append(all, r.note(t, "all", c.Slug(), "n"+strconv.Itoa(i), i < pinned).ID)
		}
		return r, c, all
	}
	pin := func(r *rig, c customers.View, id uuid.UUID, v bool) {
		if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: id, Pinned: ptr(v)}); err != nil {
			t.Fatal(err)
		}
	}
	r, c, all := setup("nsem0", 0)
	first, tok, more := pageIDs(t, r, c.Slug(), "", 2)
	for id, n := range walk(r, c.Slug(), first, tok, more) {
		if n != 1 {
			t.Errorf("unchanged pin state: %s seen %d times", id, n)
		}
	}
	r, c, _ = setup("nsem1", 4)
	first, tok, more = pageIDs(t, r, c.Slug(), "", 2)
	boundary := first[1]
	pin(r, c, boundary, false)
	seen := walk(r, c.Slug(), first, tok, more)
	if seen[boundary] != 2 {
		t.Errorf("unpinned boundary note seen %d times, documented: repeated (2)", seen[boundary])
	}
	r, c, all = setup("nsem2", 0)
	first, tok, more = pageIDs(t, r, c.Slug(), "", 2)
	var unseen uuid.UUID
	for _, id := range all {
		if id != first[0] && id != first[1] {
			unseen = id
			break
		}
	}
	pin(r, c, unseen, true)
	if walk(r, c.Slug(), first, tok, more)[unseen] != 0 {
		t.Errorf("a note pinned above the boundary is documented as skipped by the rest of the sequence")
	}
	fresh := map[uuid.UUID]int{}
	for id, n := range walk(r, c.Slug(), nil, "", true) {
		fresh[id] += n
	}
	if len(fresh) != 6 {
		t.Errorf("a fresh listing has %d notes, want all 6", len(fresh))
	}
	for id, n := range fresh {
		if n != 1 {
			t.Errorf("fresh listing: %s seen %d times", id, n)
		}
	}
}

// R2-4: the event key of a write is unique per write and does not come from the row timestamp, which is the transaction start time.
func TestNoteEventKeysAreUniquePerWrite(t *testing.T) {
	r, c := newNotesRig(t, "nkeys3")
	n := r.note(t, "all", c.Slug(), "a", false)
	for _, txt := range []string{"b", "c"} {
		if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc(txt)}); err != nil {
			t.Fatal(err)
		}
	}
	stamp := r.ownerStr(t, `SELECT (floor(extract(epoch FROM updated_at) * 1000000))::bigint::text FROM customer_notes WHERE id = $1`, n.ID)
	evs, _ := r.envelopes(t, "customer.note_updated")
	seen := map[string]bool{}
	for _, e := range evs {
		if seen[e.IK] || strings.HasSuffix(e.IK, ":"+stamp) {
			t.Errorf("key %s repeated or derived from the row timestamp %s", e.IK, stamp)
		}
		seen[e.IK] = true
	}
	if len(evs) != 2 {
		t.Fatalf("%d events", len(evs))
	}
}
