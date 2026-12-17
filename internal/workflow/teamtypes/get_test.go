package teamtypes_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func TestGetListsBindingsAndNeedsWorkflowRead(t *testing.T) {
	s := newStore()
	v, err := service(s, &fakeAuthz{}).Read(bg, &testkit.Tx{}, actor, team)
	if err != nil || len(v.Items) != 1 || v.TeamID != team || v.Version != 3 || v.DefaultWorkflowID == nil || v.TransitionMode != "strict" {
		t.Fatalf("view %+v err %v", v, err)
	}
	a := &fakeAuthz{deny: map[string]bool{"workflow.read": true}}
	if _, err = service(s, a).Read(bg, &testkit.Tx{}, actor, team); err == nil {
		t.Fatal("Get without workflow.read succeeded")
	}
	s.noTeam = true
	if _, err = service(s, &fakeAuthz{}).Read(bg, &testkit.Tx{}, actor, team); err == nil {
		t.Fatal("missing team returned a view")
	} else if c, _ := code(err); c != apperr.CodeNotFound {
		t.Fatalf("err %v", err)
	}
}

func TestNewRejectsEveryNilPort(t *testing.T) {
	s := newStore()
	full := teamtypes.Deps{Authz: &fakeAuthz{}, Store: s, Rebinds: s, Targets: s, Mode: s, Emit: s, Bump: s}
	if _, err := teamtypes.New(full); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*teamtypes.Deps){
		"authz": func(d *teamtypes.Deps) { d.Authz = nil }, "store": func(d *teamtypes.Deps) { d.Store = nil },
		"rebinds": func(d *teamtypes.Deps) { d.Rebinds = nil }, "targets": func(d *teamtypes.Deps) { d.Targets = nil },
		"mode": func(d *teamtypes.Deps) { d.Mode = nil }, "emit": func(d *teamtypes.Deps) { d.Emit = nil }, "bump": func(d *teamtypes.Deps) { d.Bump = nil },
	} {
		d := full
		mut(&d)
		if _, err := teamtypes.New(d); !errors.Is(err, teamtypes.ErrBadDeps) {
			t.Errorf("%s: nil port accepted", name)
		}
	}
}
