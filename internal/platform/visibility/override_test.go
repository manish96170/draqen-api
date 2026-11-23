package visibility

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type sink struct {
	n   atomic.Int32
	err error
}

func (s *sink) audit(context.Context, reqctx.Actor, uuid.UUID, uuid.UUID) error {
	s.n.Add(1)
	time.Sleep(time.Millisecond)
	return s.err
}

func TestOverrideFailureIsReported(t *testing.T) {
	s := &sink{err: errBoom}
	o := NewOverrideAuditor(s.audit)
	a, lvl := reqctx.Actor{WorkspaceID: wsID, UserID: usr(1)}, nid(400)
	if err := o.Record(context.Background(), a, lvl, nid(500)); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	if err := (*OverrideAuditor)(nil).Record(context.Background(), a, lvl, nid(500)); !errors.Is(err, ErrBadDeps) {
		t.Fatal(err)
	}
}

func TestLevelOverride(t *testing.T) {
	w := newWorld(archetypes())
	w.ws.Roles[0].Cells = append(w.ws.Roles[0].Cells, allowAtoms("workspace", uuid.Nil, nil, "security.level.override")...)
	w.ws.Roles[2].Cells = nil
	eng := authzOf(t, w, clock.Fake(t0))
	q := &fakeQ{}
	for name, tc := range map[string]struct {
		a    archetype
		set  string
		want bool
	}{
		"holder, setting on":  {arche("owner_member_of_all_teams"), "true", true},
		"holder, setting off": {arche("owner_member_of_all_teams"), "false", false},
		"garbage setting":     {arche("owner_member_of_all_teams"), "\"yes\"", false},
		"no atom":             {arche("developer"), "true", false},
		"customer":            {arche("customer_org_mode"), "true", false},
	} {
		got, err := LevelOverride(txCtx(q, usr(tc.a.n), epA), eng, fakeSet{val: tc.set}, q, tc.a.actor())
		if err != nil || got != tc.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if ok, _ := LevelOverride(context.Background(), nil, nil, q, reqctx.Actor{MemberType: "internal"}); ok {
		t.Fatal("nil dependencies deny")
	}
}
