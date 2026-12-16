package teamtypes_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

type visFake struct {
	statusLive, teamLive bool
	rows                 []teamtypes.HiddenFor
	replaced             int
}

func (v *visFake) StatusLive(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return v.statusLive, nil
}

func (v *visFake) TeamLive(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return v.teamLive, nil
}

func (v *visFake) Hidden(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) ([]teamtypes.HiddenFor, error) {
	return v.rows, nil
}

func (v *visFake) Replace(_ context.Context, _ db.Querier, _, _, _ uuid.UUID, rows []teamtypes.HiddenFor) error {
	v.rows, v.replaced = rows, v.replaced+1
	return nil
}

func newVis(t *testing.T, a *fakeAuthz, f *visFake, s *store) *teamtypes.Visibility {
	t.Helper()
	v, err := teamtypes.NewVisibility(a, f, s, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func role(r uuid.UUID) teamtypes.HiddenFor {
	return teamtypes.HiddenFor{SubjectType: "role", RoleID: &r}
}

func TestVisibilityPutReplacesBumpsAndEmits(t *testing.T) {
	f, s := &visFake{statusLive: true, teamLive: true}, newStore()
	v := newVis(t, &fakeAuthz{}, f, s)
	in := []teamtypes.HiddenFor{role(id("r2")), role(id("r1")), role(id("r1")), {SubjectType: "member_type", MemberType: "customer"}}
	got, err := v.Replace(bg, &testkit.Tx{}, actor, team, id("status"), in)
	if err != nil || len(got.HiddenFor) != 3 || f.replaced != 1 || s.bumps != 1 || len(s.emitted) != 1 || s.emitted[0] != "status.visibility_changed" {
		t.Fatalf("got %+v err %v replaced %d bumps %d emitted %v", got, err, f.replaced, s.bumps, s.emitted)
	}
	back, err := v.Read(bg, &testkit.Tx{}, actor, team, id("status"))
	if err != nil || len(back.HiddenFor) != 3 || back.TeamID != team {
		t.Fatalf("get %+v %v", back, err)
	}
}

func TestVisibilityPutRejectsBadSubjectsBeforeWriting(t *testing.T) {
	r := id("r")
	bad := map[string]teamtypes.HiddenFor{
		"unknown type":      {SubjectType: "org"},
		"role without id":   {SubjectType: "role"},
		"everyone with id":  {SubjectType: "everyone", RoleID: &r},
		"role with group":   {SubjectType: "role", RoleID: &r, GroupID: &r},
		"member type empty": {SubjectType: "member_type"},
		"member type bad":   {SubjectType: "member_type", MemberType: "robot"},
	}
	for name, h := range bad {
		f, s := &visFake{statusLive: true, teamLive: true}, newStore()
		_, err := newVis(t, &fakeAuthz{}, f, s).Replace(bg, &testkit.Tx{}, actor, team, id("status"), []teamtypes.HiddenFor{h})
		if c, _ := code(err); c != apperr.CodeValidationFailed || f.replaced != 0 || s.bumps != 0 {
			t.Errorf("%s: %v replaced %d bumps %d", name, err, f.replaced, s.bumps)
		}
	}
}

func TestVisibilityAuthorizationAndAbsentFacts(t *testing.T) {
	f, s := &visFake{statusLive: true, teamLive: true}, newStore()
	deny := &fakeAuthz{deny: map[string]bool{teamtypes.AtomVisibility: true}}
	if _, err := newVis(t, deny, f, s).Replace(bg, &testkit.Tx{}, actor, team, id("st"), nil); err == nil || f.replaced != 0 {
		t.Fatalf("put without the manage atom: %v", err)
	}
	for name, vf := range map[string]*visFake{"status gone": {teamLive: true}, "team gone": {statusLive: true}} {
		_, err := newVis(t, &fakeAuthz{}, vf, s).Replace(bg, &testkit.Tx{}, actor, team, id("st"), nil)
		if c, _ := code(err); c != apperr.CodeNotFound || vf.replaced != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := teamtypes.NewVisibility(nil, f, s, s); !errors.Is(err, teamtypes.ErrBadDeps) {
		t.Fatal("nil authorizer accepted")
	}
}

// The rows name roles and groups: customers, guests and callers of unknown member type get 404 on read and write, never the rows.
func TestVisibilityIsInternalOnly(t *testing.T) {
	for _, mt := range []reqctx.MemberType{"customer", "guest", ""} {
		f, s := &visFake{statusLive: true, teamLive: true, rows: []teamtypes.HiddenFor{role(id("r"))}}, newStore()
		a := reqctx.Actor{WorkspaceID: ws, UserID: id("u"), MemberType: mt}
		v := newVis(t, &fakeAuthz{}, f, s)
		if _, err := v.Read(bg, &testkit.Tx{}, a, team, id("st")); err == nil {
			t.Errorf("member type %q read the rows", mt)
		} else if c, _ := code(err); c != apperr.CodeNotFound {
			t.Errorf("member type %q: %v", mt, err)
		}
		if _, err := v.Replace(bg, &testkit.Tx{}, a, team, id("st"), nil); err == nil || f.replaced != 0 {
			t.Errorf("member type %q wrote the rows: %v", mt, err)
		}
	}
}

func TestVisibilityNeedsAWorkspace(t *testing.T) {
	f, s := &visFake{statusLive: true, teamLive: true}, newStore()
	_, err := newVis(t, &fakeAuthz{}, f, s).Read(context.Background(), &testkit.Tx{}, reqctx.Actor{MemberType: "internal"}, team, id("st"))
	if !errors.Is(err, teamtypes.ErrNoWorkspace) {
		t.Fatalf("err %v", err)
	}
}
