//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func newNotesRig(t *testing.T, tag string) (*rig, customers.View) {
	r := newRig(t, tag, notePpl)
	return r, r.create(t, "all", customers.CreateInput{Name: "Acme"})
}

func TestNoteSerializedKeysAreTheContractKeys(t *testing.T) {
	r, c := newNotesRig(t, "nkeys")
	n := r.note(t, "all", c.Slug(), "hello", false)
	got := keys(t, n)
	for _, k := range []string{"id", "customer_id", "author_id", "body", "is_pinned", "edited_at", "created_at"} {
		if _, ok := got[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	if len(got) != 7 || string(got["edited_at"]) != "null" {
		t.Errorf("keys %v", got)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(got["body"], &body); err != nil || len(body) != 2 {
		t.Errorf("body %s", got["body"])
	}
	pg, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug()})
	if err != nil || len(pg.Nodes) != 1 {
		t.Fatal(err, pg)
	}
	raw, _ := json.Marshal(customers.NotePage{Nodes: nil})
	if string(raw) == "" {
		t.Fatal("unreachable")
	}
	empty, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: r.create(t, "all", customers.CreateInput{Name: "Zed"}).Slug()})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(empty); string(b) != `{"nodes":[],"page_info":{"has_next_page":false,"end_cursor":null}}` {
		t.Errorf("empty page %s", b)
	}
}

func TestNotesAuthorizationUsesTheRealAuthorizerIncludingOwnOnly(t *testing.T) {
	r, c := newNotesRig(t, "nauth")
	mine := r.note(t, "own", c.Slug(), "mine", false)
	theirs := r.note(t, "all", c.Slug(), "theirs", false)
	up := func(tag string, n customers.Note) error {
		_, err := r.svc.UpdateNote(r.ctx, r.actor(tag), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("changed")})
		return err
	}
	del := func(tag string, n customers.Note) error {
		return r.svc.DeleteNote(r.ctx, r.actor(tag), customers.NoteRef{Ref: c.Slug(), NoteID: n.ID})
	}
	for name, err := range map[string]error{"own edits own": up("own", mine), "all edits any": up("all", mine), "all edits other": up("all", theirs)} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	forb := string(apperr.CodeForbidden)
	for name, err := range map[string]error{"own edits other": up("own", theirs), "own deletes other": del("own", theirs), "reader edits": up("reader", mine),
		"nogrant edits": up("nogrant", mine), "own2 edits own's": up("own2", mine)} {
		if code(err) != forb {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.svc.CreateNote(r.ctx, r.actor("reader"), customers.NoteCreate{Ref: c.Slug(), Body: doc("x")}); code(err) != forb {
		t.Errorf("reader create: %v", err)
	}
	if err := del("own", mine); err != nil {
		t.Fatal(err)
	}
	if err := del("own", mine); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if err := del("all", theirs); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CreateNote(r.ctx, r.actor("custmem"), customers.NoteCreate{Ref: c.Slug(), Body: doc("x")}); code(err) != forb {
		t.Errorf("customer-type create: %v", err)
	}
}

func TestNotesHideOutOfScopeCustomersWithIdenticalNotFound(t *testing.T) {
	r, c := newNotesRig(t, "nscope")
	n := r.note(t, "all", c.Slug(), "x", false)
	gone := r.insertRaw(t, "Gone", "deleted_at=now()")
	ids := []uuid.UUID{gone, uuid.New()}
	var first string
	for i, id := range ids {
		_, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: id.String(), Body: doc("x")})
		_, err2 := r.svc.ListNotes(r.ctx, r.actor("all"), customers.NoteListQuery{Ref: id.String()})
		if code(err) != string(apperr.CodeNotFound) || problem(t, err) != problem(t, err2) {
			t.Fatalf("%v / %v", err, err2)
		}
		if i == 0 {
			first = problem(t, err)
		} else if problem(t, err) != first {
			t.Error("deleted and missing differ")
		}
	}
	_, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: uuid.New(), Pinned: ptr(true)})
	if code(err) != string(apperr.CodeNotFound) {
		t.Errorf("missing note: %v", err)
	}
	if _, err = r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: gone.String(), NoteID: n.ID, Pinned: ptr(true)}); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("note under another customer: %v", err)
	}
}

func TestPinnedFirstAndAtMostFive(t *testing.T) {
	r, c := newNotesRig(t, "npin")
	var all []customers.Note
	for i := 0; i < 5; i++ {
		all = append(all, r.note(t, "all", c.Slug(), "p"+string(rune('a'+i)), true))
	}
	if _, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: c.Slug(), Body: doc("six"), Pinned: true}); code(err) != customers.CodePinnedLimit {
		t.Fatalf("sixth pinned: %v", err)
	}
	plain := r.note(t, "all", c.Slug(), "plain", false)
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: plain.ID, Pinned: ptr(true)}); code(err) != customers.CodePinnedLimit {
		t.Fatalf("pin sixth: %v", err)
	}
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: all[0].ID, Pinned: ptr(true)}); err != nil {
		t.Fatalf("pin of an already pinned note: %v", err)
	}
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: all[0].ID, Pinned: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: plain.ID, Pinned: ptr(true)}); err != nil {
		t.Fatalf("pin after unpin: %v", err)
	}
	if err := r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: plain.ID}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customer_notes WHERE is_pinned AND deleted_at IS NULL`); n != 4 {
		t.Errorf("pinned live = %d, want 4 (a deleted note is unpinned)", n)
	}
	pg, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug()})
	if err != nil || len(pg.Nodes) != 5 {
		t.Fatal(err, len(pg.Nodes))
	}
	for i, n := range pg.Nodes {
		if n.IsPinned != (i < 4) {
			t.Errorf("node %d pinned=%v: pinned notes come first", i, n.IsPinned)
		}
	}
}

