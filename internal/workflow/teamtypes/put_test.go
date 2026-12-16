package teamtypes_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func put(t *testing.T, s *store, a *fakeAuthz, in teamtypes.Input) (teamtypes.Result, error) {
	t.Helper()
	return service(s, a).Replace(bg, &testkit.Tx{}, actor, team, in)
}

func item(typ, wf uuid.UUID, enabled bool, pos int, m ...rebind.Pair) teamtypes.ItemInput {
	return teamtypes.ItemInput{IssueTypeID: typ, WorkflowID: wf, Enabled: enabled, Position: pos, StatusMapping: m}
}

func code(err error) (apperr.Code, *apperr.Error) {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code, ae
	}
	return "", nil
}

func TestPutNeedsBothAtomsAndChecksThemBeforeAnyWrite(t *testing.T) {
	for _, denied := range []string{teamtypes.AtomEnable, teamtypes.AtomWorkflow} {
		s := newStore()
		a := &fakeAuthz{deny: map[string]bool{denied: true}}
		_, err := put(t, s, a, teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typB, wf1, true, 2)}})
		if c, _ := code(err); c != apperr.CodeForbidden {
			t.Fatalf("%s denied: %v", denied, err)
		}
		if len(s.rows) != 1 || s.bumps != 0 || s.version != 3 {
			t.Fatalf("%s denied but state moved: rows %d bumps %d version %d", denied, len(s.rows), s.bumps, s.version)
		}
	}
}

func TestPutEnablesDisablesAndOrders(t *testing.T) {
	s := newStore()
	res, err := put(t, s, &fakeAuthz{}, teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typB, wf1, true, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	if !s.rows[typB].Enabled || s.rows[typA].Enabled {
		t.Fatalf("typB enabled=%v typA enabled=%v: a listed row is written, an unlisted one is disabled", s.rows[typB].Enabled, s.rows[typA].Enabled)
	}
	if res.JobID != uuid.Nil || res.View.Version != 4 || len(res.View.Items) != 2 || res.View.TransitionMode != "strict" {
		t.Fatalf("result %+v", res)
	}
	want := map[string]bool{"issue_type.team_enabled": true, "issue_type.team_disabled": true}
	for _, e := range s.emitted {
		delete(want, e)
	}
	if len(want) != 0 {
		t.Fatalf("emitted %v", s.emitted)
	}
}

func TestPutTakesTheEpochBeforeTheTeamRow(t *testing.T) {
	s := newStore()
	if _, err := put(t, s, &fakeAuthz{}, teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf1, true, 5)}}); err != nil {
		t.Fatal(err)
	}
	if len(s.order) < 2 || s.order[0] != "bump" || s.order[1] != "team-lock" {
		t.Fatalf("lock order %v: the epoch row (step 1) must come before the team row", s.order)
	}
}

func TestPutStaleVersionIsConflictWithCurrent(t *testing.T) {
	s := newStore()
	_, err := put(t, s, &fakeAuthz{}, teamtypes.Input{ExpectedVersion: 2, Items: []teamtypes.ItemInput{item(typB, wf1, true, 0)}})
	c, ae := code(err)
	if c != apperr.CodeConflict || ae.Extensions["current"] == nil || len(s.rows) != 1 {
		t.Fatalf("err %v rows %d", err, len(s.rows))
	}
}

func TestPutValidation(t *testing.T) {
	cases := map[string]teamtypes.Input{
		"duplicate type":   {ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf1, true, 0), item(typA, wf1, true, 1)}},
		"negative pos":     {ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf1, true, -1)}},
		"unknown type":     {ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(id("nope"), wf1, true, 0)}},
		"unknown workflow": {ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, id("nope"), true, 0)}},
		"unknown default":  {ExpectedVersion: 3, DefaultWorkflowID: ptr(id("nope"))},
	}
	for name, in := range cases {
		s := newStore()
		_, err := put(t, s, &fakeAuthz{}, in)
		c, ae := code(err)
		if c != apperr.CodeValidationFailed || ae.Status != 422 {
			t.Errorf("%s: %v", name, err)
		}
		if s.rows[typA].Position != 1 || len(s.rows) != 1 {
			t.Errorf("%s: wrote before validating", name)
		}
	}
}

func TestPutMissingTeamIs404(t *testing.T) {
	s := newStore()
	s.noTeam = true
	_, err := put(t, s, &fakeAuthz{}, teamtypes.Input{ExpectedVersion: 3})
	if c, _ := code(err); c != apperr.CodeNotFound {
		t.Fatalf("err %v", err)
	}
}
