package authzcache

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func TestParseCond(t *testing.T) {
	got, err := parseCond([]byte(`{"v":1,"all":[{"op":"own_only"},{"op":"status_category_in","values":["started"]},{"op":"future"}]}`))
	if err != nil || len(got) != 3 || got[1].Values[0] != "started" || got[2].Op != "future" {
		t.Errorf("%+v %v", got, err)
	}
	if c, err := parseCond(nil); c != nil || err != nil {
		t.Errorf("null condition: %+v %v", c, err)
	}
	if _, err := parseCond([]byte(`[1]`)); !errors.Is(err, ErrBadCondition) {
		t.Errorf("got %v", err)
	}
}

func TestWithDraft(t *testing.T) {
	base := &authz.WorkspaceSnapshot{WorkspaceID: wsA, RolesEpoch: 5, Roles: []authz.Role{
		{ID: rOwner, Cells: []authz.Cell{{Atom: "issue.read", Effect: "allow"}}}, {ID: rDev, Cells: []authz.Cell{{Atom: "issue.read", Effect: "allow"}}}}}
	extra := id(23)
	d := WithDraft(base, Draft{Upsert: []authz.Role{{ID: rDev, Cells: []authz.Cell{{Atom: "issue.delete", Effect: "allow"}}}, {ID: extra}}, Delete: []uuid.UUID{rOwner}})
	if len(d.Roles) != 2 || d.Roles[0].ID != rDev || d.Roles[0].Cells[0].Atom != "issue.delete" || d.Roles[1].ID != extra {
		t.Errorf("draft: %+v", d.Roles)
	}
	if len(base.Roles) != 2 || len(base.Roles[1].Cells) != 1 || base.Roles[1].Cells[0].Atom != "issue.read" || base.Roles[0].ID != rOwner {
		t.Errorf("the base snapshot changed: %+v", base.Roles)
	}
}

func TestMixedLoadAndBumpsUnderRace(t *testing.T) {
	r := newRig(t, nil)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ws, u := wsA, u1
			if i%2 == 1 {
				ws, u = wsB, u2
			}
			for j := range 40 {
				switch j % 5 {
				case 0:
					r.bump(ws, 1, 0)
				case 1:
					r.l.Invalidate(ws)
				case 2:
					r.l.InvalidateActor(ws, u)
				}
				// a bump racing every attempt is the one allowed failure
				if s, err := r.l.Workspace(r.ctx(ws), r.q, ws); (err != nil && !errors.Is(err, ErrEpochRaced)) || (err == nil && s.WorkspaceID != ws) {
					t.Errorf("workspace: %v", err)
				}
				if s, err := r.l.Actor(r.ctx(ws), r.q, ws, u); (err != nil && !errors.Is(err, ErrEpochRaced)) || (err == nil && (s.UserID != u || s.WorkspaceID != ws)) {
					t.Errorf("actor: %v", err)
				}
			}
		}()
	}
	wg.Wait()
}
