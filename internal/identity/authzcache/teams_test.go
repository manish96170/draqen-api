package authzcache

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

type inheritSet struct {
	settings.Service
	on map[uuid.UUID]bool
}

func (s inheritSet) Resolve(_ context.Context, _ db.Querier, _ uuid.UUID, k settings.Key, c settings.Context) (settings.Resolved, error) {
	if k != InheritSetting {
		return settings.Resolved{}, errFake
	}
	return settings.Resolved{Value: json.RawMessage(map[bool]string{true: "true", false: "false"}[s.on[c.TeamID]])}, nil
}

func TestTeamsCarryAncestorsAndTheInheritSetting(t *testing.T) {
	t1, t2, t3 := id(61), id(62), id(63)
	for name, svc := range map[string]settings.Service{"no settings service": nil, "setting on for t2": inheritSet{on: map[uuid.UUID]bool{t2: true}}} {
		r := newRig(t, func(c *Config) { c.Settings = svc })
		r.q.with(wsA, func(w *fakeWS) {
			w.teamRows = [][]any{{t1, (*uuid.UUID)(nil)}, {t2, &t1}, {t3, &t1}, {t3, &t2}}
		})
		s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
		if err != nil || len(s.Teams) != 3 || len(s.Teams[t3].Ancestors) != 2 || len(s.Teams[t1].Ancestors) != 0 {
			t.Fatalf("%s: %+v %v", name, s.Teams, err)
		}
		if got := s.Teams[t2].InheritAccess; got != (svc != nil) || s.Teams[t3].InheritAccess {
			t.Errorf("%s: t2 inherits %v, t3 %v", name, got, s.Teams[t3].InheritAccess)
		}
	}
}

func TestSettingsFailureFailsTheLoad(t *testing.T) {
	r := newRig(t, func(c *Config) { c.Settings = inheritSet{} })
	r.q.with(wsA, func(w *fakeWS) { w.teamRows = [][]any{{id(61), (*uuid.UUID)(nil)}} })
	r.l.cfg.Settings = failSet{}
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err == nil {
		t.Error("a failing setting read must fail the load, not default to a value")
	}
}

type failSet struct{ settings.Service }

func (failSet) Resolve(context.Context, db.Querier, uuid.UUID, settings.Key, settings.Context) (settings.Resolved, error) {
	return settings.Resolved{}, errFake
}
