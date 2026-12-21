//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestNoteCursorsHoldOnlyTheIDAndBindThePrincipal(t *testing.T) {
	r, c := newNotesRig(t, "ncur")
	other := r.create(t, "all", customers.CreateInput{Name: "Other"})
	var want []uuid.UUID
	for i := 0; i < 5; i++ {
		want = append(want, r.note(t, "all", c.Slug(), "n"+string(rune('a'+i)), i == 0).ID)
	}
	var got []uuid.UUID
	var tok string
	var first *string
	for pages := 0; pages < 10; pages++ {
		pg, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug(), First: 2, After: tok})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range pg.Nodes {
			got = append(got, n.ID)
		}
		if first == nil {
			first = pg.PageInfo.EndCursor
		}
		if !pg.PageInfo.HasNextPage {
			break
		}
		tok = *pg.PageInfo.EndCursor
	}
	if len(got) != 5 || got[0] != want[0] {
		t.Fatalf("pages %v, want pinned first of %v", got, want)
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range got {
		seen[id] = true
	}
	if len(seen) != 5 {
		t.Errorf("a note repeated across pages: %v", got)
	}
	for name, tc := range map[string]struct {
		tag, ref string
	}{"another principal": {"all2", c.Slug()}, "another customer": {"reader", other.Slug()}} {
		_, err := r.svc.ListNotes(r.ctx, r.actor(tc.tag), customers.NoteListQuery{Ref: tc.ref, First: 2, After: *first})
		if code(err) != customers.CodeCursorInvalid {
			t.Errorf("%s replayed a cursor: %v", name, err)
		}
	}
	if _, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug(), After: "junk"}); code(err) != customers.CodeCursorInvalid {
		t.Errorf("junk cursor: %v", err)
	}
	raw, err := r.ring.Open("customers.notes", []byte(strings.Join([]string{customers.ActorKeyForTest(r.actor("reader")), r.ws.String(), c.ID().String()}, "|")), *first)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || len(m) != 3 {
		t.Errorf("cursor payload %s holds more than id, pinned flag and created_at", raw)
	}
}

func TestNoteCursorOfADeletedRowContinuesFromItsPosition(t *testing.T) {
	r, c := newNotesRig(t, "nstale")
	a, b := r.note(t, "all", c.Slug(), "a", false), r.note(t, "all", c.Slug(), "b", false)
	pg, err := r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug(), First: 1})
	if err != nil || len(pg.Nodes) != 1 || pg.Nodes[0].ID != b.ID {
		t.Fatal(err, pg)
	}
	if err = r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: c.Slug(), NoteID: b.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug(), First: 1, After: *pg.PageInfo.EndCursor})
	if err != nil {
		t.Fatalf("a deleted last row must not break the cursor: %v", err)
	}
	if rest, _, _ := pageIDs(t, r, c.Slug(), *pg.PageInfo.EndCursor, 5); len(rest) != 1 || rest[0] != a.ID {
		t.Fatalf("rest %v, want [%s]", rest, a.ID)
	}
	if _, err = r.svc.ListNotes(r.ctx, r.actor("reader"), customers.NoteListQuery{Ref: c.Slug(), First: 251}); code(err) != "invalid" {
		t.Errorf("first=251: %v", err)
	}
}
