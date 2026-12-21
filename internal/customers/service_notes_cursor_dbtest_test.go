//go:build dbtest

package customers_test

import (
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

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

func walkPages(t *testing.T, r *rig, ref string, first []uuid.UUID, tok string, more bool) map[uuid.UUID]int {
	t.Helper()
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

func seedSix(t *testing.T, tag string, pinned int) (*rig, customers.View, []uuid.UUID) {
	r, c := newNotesRig(t, tag)
	var all []uuid.UUID
	for i := 0; i < 6; i++ {
		all = append(all, r.note(t, "all", c.Slug(), "n"+strconv.Itoa(i), i < pinned).ID)
	}
	return r, c, all
}

func (r *rig) setPin(t *testing.T, c customers.View, id uuid.UUID, v bool) {
	t.Helper()
	if _, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: id, Pinned: ptr(v)}); err != nil {
		t.Fatal(err)
	}
}

// R2-3 (documented semantics of noteCursor, not a snapshot): with an unchanged pin state a sequence returns every note once; unpinning the boundary note
// repeats it on a later page; pinning a not-yet-seen note moves it above the boundary so the rest of the sequence skips it; a fresh listing always has
// every live note exactly once.
func TestNoteCursorSemanticsUnderPinChanges(t *testing.T) {
	r, c, _ := seedSix(t, "nsem0", 0)
	first, tok, more := pageIDs(t, r, c.Slug(), "", 2)
	for id, n := range walkPages(t, r, c.Slug(), first, tok, more) {
		if n != 1 {
			t.Errorf("unchanged pin state: %s seen %d times", id, n)
		}
	}
	r, c, _ = seedSix(t, "nsem1", 4)
	first, tok, more = pageIDs(t, r, c.Slug(), "", 2)
	r.setPin(t, c, first[1], false)
	if n := walkPages(t, r, c.Slug(), first, tok, more)[first[1]]; n != 2 {
		t.Errorf("unpinned boundary note seen %d times, documented: repeated (2)", n)
	}
	r, c, all := seedSix(t, "nsem2", 0)
	first, tok, more = pageIDs(t, r, c.Slug(), "", 2)
	unseen := all[0]
	if unseen == first[0] || unseen == first[1] {
		unseen = all[5]
	}
	r.setPin(t, c, unseen, true)
	if n := walkPages(t, r, c.Slug(), first, tok, more)[unseen]; n != 0 {
		t.Errorf("a note pinned above the boundary is documented as skipped by the rest of the sequence, seen %d", n)
	}
	freshFirst, freshTok, freshMore := pageIDs(t, r, c.Slug(), "", 2)
	fresh := walkPages(t, r, c.Slug(), freshFirst, freshTok, freshMore)
	if len(fresh) != 6 {
		t.Errorf("a fresh listing has %d notes, want all 6", len(fresh))
	}
	for id, n := range fresh {
		if n != 1 {
			t.Errorf("fresh listing: %s seen %d times", id, n)
		}
	}
}
