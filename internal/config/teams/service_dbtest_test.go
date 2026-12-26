//go:build dbtest

package teams_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/config/teams"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestCreateWritesClosureAndEvent(t *testing.T) {
	r := newRig(t, "c1")
	root := r.mustCreate(t, "ab", false, nil)
	kid := r.mustCreate(t, "KID", false, &root.ID)
	if root.Key != "AB" || root.Version != 1 || kid.ParentTeamID == nil {
		t.Fatalf("root %+v kid %+v", root, kid)
	}
	got := r.scalar(t, `SELECT string_agg(ancestor_id::text || ':' || depth, ',' ORDER BY depth) FROM team_closure WHERE descendant_id = $1`, kid.ID)
	if want := fmt.Sprintf("%s:0,%s:1", kid.ID, root.ID); got != want {
		t.Fatalf("closure %q, want %q", got, want)
	}
	if got := strings.Join(r.ev.types(), ","); got != "team.created,team.created" {
		t.Fatalf("events %s", got)
	}
}

func TestKeyRulesOnCreate(t *testing.T) {
	r := newRig(t, "k1")
	r.mustCreate(t, "DQ", false, nil)
	for key, want := range map[string]error{"d": teams.ErrBadKey, "1AB": teams.ErrBadKey, "ABCDEFGHIJK": teams.ErrBadKey, "A-B": teams.ErrBadKey,
		"api": teams.ErrKeyReserved, "me": teams.ErrKeyReserved, "dq": teams.ErrKeyTaken} {
		_, err := r.create(t, r.adm, teams.CreateInput{Key: key, Name: "x"})
		is(t, err, want)
	}
	_, err := r.create(t, r.adm, teams.CreateInput{Key: "OKK", Name: ""})
	var fe *teams.FieldError
	if !errors.As(err, &fe) || fe.Path != "name" {
		t.Fatalf("name error %v", err)
	}
}

func TestKeyChangeAliasAndRefusals(t *testing.T) {
	r := newRig(t, "k2")
	a := r.mustCreate(t, "AAA", false, nil)
	b := r.mustCreate(t, "BBB", false, nil)
	k := "CCC"
	a2, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k})
	if err != nil || a2.Key != "CCC" || a2.Version != 2 {
		t.Fatalf("%+v %v", a2, err)
	}
	if got := r.scalar(t, `SELECT key::text FROM team_key_aliases WHERE team_id = $1`, a.ID); got != "AAA" {
		t.Fatalf("alias %q", got)
	}
	last := r.ev.types()[len(r.ev.types())-1]
	if last != "team.key_changed" {
		t.Fatalf("events %v", r.ev.types())
	}
	for _, taken := range []string{"AAA", "BBB", "CCC"} { // old key of the same team (QB-4 held), another team's key, own current key is a no-op
		_, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 2, Key: &taken})
		if taken == "CCC" {
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		is(t, err, teams.ErrKeyTaken)
	}
	if _, err := r.update(r.adm, b.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &[]string{"AAA"}[0]}); !errors.Is(err, teams.ErrKeyTaken) {
		t.Fatalf("another team's alias: %v", err)
	}
}

func TestAliasLimit(t *testing.T) {
	r := newRig(t, "al")
	a := r.mustCreate(t, "AA0", false, nil)
	v := 1
	for i := 1; i <= teams.MaxAliases; i++ {
		k := fmt.Sprintf("AA%d", i)
		if tm, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: v, Key: &k}); err != nil {
			t.Fatalf("change %d: %v", i, err)
		} else {
			v = tm.Version
		}
	}
	k := "ZZZ"
	_, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: v, Key: &k})
	is(t, err, teams.ErrAliasLimit)
	if got := r.scalar(t, `SELECT count(*)::text FROM team_key_aliases WHERE team_id = $1`, a.ID); got != "20" {
		t.Fatalf("aliases %s", got)
	}
}

func TestLockedKeyNeedsConfirmationAndPermission(t *testing.T) {
	r := newRig(t, "k3")
	a := r.mustCreate(t, "LKA", false, nil)
	r.lock(t, r.adm, a.ID)
	k := "LKB"
	_, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k})
	var ce *teams.ConfirmationError
	if !errors.As(err, &ce) || ce.Impact.RedirectedIssueCount != 7 || !ce.Impact.Locked || ce.Impact.ToKey != "LKB" {
		t.Fatalf("%v", err)
	}
	r.members.Revoke(r.ws, r.adm, "team.key.change")
	r.az.DenyAtoms("team.key.change")
	if _, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k, ConfirmKeyChange: true}); err == nil || errors.Is(err, teams.ErrNotFound) {
		t.Fatalf("missing permission must be forbidden, got %v", err)
	}
	if got := r.scalar(t, `SELECT key::text FROM teams WHERE id = $1`, a.ID); got != "LKA" {
		t.Fatal("key changed without permission")
	}
}

func TestVersionConflictAndPatch(t *testing.T) {
	r := newRig(t, "v1")
	a := r.mustCreate(t, "VVV", false, nil)
	n, d, col := "New", "desc", "#112233"
	a2, err := r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Name: &n, Description: &d, Color: &col})
	if err != nil || a2.Name != "New" || *a2.Description != "desc" || a2.Version != 2 {
		t.Fatalf("%+v %v", a2, err)
	}
	_, err = r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Name: &n})
	var cf *teams.ConflictError
	if !errors.As(err, &cf) || cf.Current.Version != 2 {
		t.Fatalf("%v", err)
	}
	bad := "red"
	_, err = r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 2, Color: &bad})
	var fe *teams.FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("%v", err)
	}
}

func (r *rig) lock(t *testing.T, user, team uuid.UUID) {
	t.Helper()
	err := r.h.WithTx(r.as(r.ws, user), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		return r.svc.LockKey(ctx, tx.Raw(), r.ws, team)
	})
	if err != nil {
		t.Fatal(err)
	}
}
