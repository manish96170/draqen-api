//go:build dbtest

package teams_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/config/teams"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestPrivateTeamHiddenFromNonMember(t *testing.T) {
	r := newRig(t, "p1")
	priv := r.mustCreate(t, "PRV", true, nil)
	r.members.Revoke(r.ws, r.dev, "team.private.view_all")
	r.az.DenyAtoms() // nothing denied globally; the member-level revoke is what hides the team
	n := "Hacked"
	_, err := r.update(r.dev, priv.ID, teams.UpdateInput{ExpectedVersion: 1, Name: &n})
	is(t, err, teams.ErrNotFound)
	_, err = r.create(t, r.dev, teams.CreateInput{Key: "KID", Name: "k", IsPrivate: true, ParentTeamID: &priv.ID})
	is(t, err, teams.ErrParentNotFound)
	missing := uuid.New()
	_, err2 := r.create(t, r.dev, teams.CreateInput{Key: "KIE", Name: "k", ParentTeamID: &missing})
	is(t, err2, teams.ErrParentNotFound)
	if got := r.scalar(t, `SELECT name FROM teams WHERE id = $1`, priv.ID); got == "Hacked" {
		t.Fatal("hidden team was edited")
	}
}

func TestPrivateTeamMemberAndViewAllSee(t *testing.T) {
	r := newRig(t, "p2")
	priv := r.mustCreate(t, "PRV", true, nil)
	r.owner(t, `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ('`+r.ws.String()+`', '`+priv.ID.String()+`', '`+r.dev.String()+`')`)
	r.members.Revoke(r.ws, r.dev, "team.private.view_all")
	n := "Renamed"
	if _, err := r.update(r.dev, priv.ID, teams.UpdateInput{ExpectedVersion: 1, Name: &n}); err != nil {
		t.Fatalf("member: %v", err)
	}
	if _, err := r.update(r.adm, priv.ID, teams.UpdateInput{ExpectedVersion: 2, Name: &n}); err != nil {
		t.Fatalf("view_all holder: %v", err)
	}
}

func TestCrossTenant(t *testing.T) {
	r := newRig(t, "x1")
	a := r.mustCreate(t, "XAA", false, nil)
	wsB := id("x1-wsB")
	r.tdb.OwnerExec(t, replaceWS(seedTmpl, wsB))
	admB := md5ID(wsB, "adm")
	var tb teams.Team
	err := r.h.WithTx(r.as(wsB, admB), db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) (e error) {
		tb, e = r.svc.Create(ctx, tx, teams.CreateInput{Key: "XAA", Name: "same key, other workspace"})
		return
	})
	if err != nil {
		t.Fatalf("keys are per workspace: %v", err)
	}
	n := "Pwned"
	err = r.h.WithTx(r.as(wsB, admB), db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.Update(ctx, tx, a.ID, teams.UpdateInput{ExpectedVersion: 1, Name: &n})
		return e
	})
	is(t, err, teams.ErrNotFound)
	err = r.h.WithTx(r.as(wsB, admB), db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) error {
		return r.svc.LockKey(ctx, tx.Raw(), wsB, a.ID)
	})
	is(t, err, teams.ErrNotFound)
	err = r.h.WithTx(r.as(wsB, admB), db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) error {
		return r.svc.LockKey(ctx, tx.Raw(), r.ws, a.ID) // names a workspace other than the transaction's
	})
	is(t, err, teams.ErrTenantMismatch)
	if tb.ID == a.ID || r.scalar(t, `SELECT coalesce(key_locked_at::text, 'unset') FROM teams WHERE id = $1`, a.ID) != "unset" {
		t.Fatal("foreign workspace changed the team")
	}
}

func TestParentRulesRefusedByTree(t *testing.T) {
	r := newRig(t, "p3")
	priv := r.mustCreate(t, "PRV", true, nil)
	_, err := r.create(t, r.adm, teams.CreateInput{Key: "PUB", Name: "pub child of private", ParentTeamID: &priv.ID})
	is(t, err, teams.ErrInvalidTree)
}

func replaceWS(tmpl string, ws uuid.UUID) string {
	return strings.ReplaceAll(tmpl, ":WS:", ws.String())
}
