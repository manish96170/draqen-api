package authzcache

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestTeamsCarryAncestorsAndTheInheritSetting(t *testing.T) {
	t1, t2, t3 := id(61), id(62), id(63)
	on := func(_ context.Context, _ db.Querier, _, team uuid.UUID) (bool, error) { return team == t2, nil }
	for name, fn := range map[string]InheritFunc{"no resolver": nil, "setting on for t2": on} {
		r := newRig(t, func(c *Config) { c.Inherit = fn })
		r.q.with(wsA, func(w *fakeWS) {
			w.teamRows = [][]any{{t1, (*uuid.UUID)(nil)}, {t2, &t1}, {t3, &t1}, {t3, &t2}}
		})
		s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
		if err != nil || len(s.Teams) != 3 || len(s.Teams[t3].Ancestors) != 2 || len(s.Teams[t1].Ancestors) != 0 {
			t.Fatalf("%s: %+v %v", name, s.Teams, err)
		}
		if got := s.Teams[t2].InheritAccess; got != (fn != nil) || s.Teams[t3].InheritAccess || s.Teams[t1].InheritAccess {
			t.Errorf("%s: t2 inherits %v, t3 %v", name, got, s.Teams[t3].InheritAccess)
		}
	}
}

func TestInheritFailureFailsTheLoad(t *testing.T) {
	r := newRig(t, func(c *Config) {
		c.Inherit = func(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) { return false, errFake }
	})
	r.q.with(wsA, func(w *fakeWS) { w.teamRows = [][]any{{id(61), (*uuid.UUID)(nil)}} })
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err == nil {
		t.Error("a failing setting read must fail the load, not default to a value")
	}
	if r.l.wsC.size() != 0 {
		t.Error("a failed load was cached")
	}
}
