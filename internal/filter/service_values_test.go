package filter

import (
	"context"
	"errors"
	"testing"
)

type fakeRes map[string]RefStatus

func (f fakeRes) ResolveRef(_ context.Context, _, ref string) (string, RefStatus, error) {
	return "id-" + ref, f[ref], nil
}

func TestResolveID(t *testing.T) {
	ctx := context.Background()
	v := Viewer{UserID: "u1", TeamIDs: []string{"t1", "t2"}}
	r := fakeRes{"DQ": RefOK, "SEC": RefHidden}
	u := "0A0A0A0A-0000-0000-0000-000000000001"
	if s, err := ResolveID(ctx, r, v, TUser, "me"); err != nil || s.IDs[0] != "u1" {
		t.Fatal(s, err)
	}
	if _, err := ResolveID(ctx, r, Viewer{}, TUser, "me"); !errors.Is(err, ErrMeUnavailable) {
		t.Fatal(err)
	}
	if s, _ := ResolveID(ctx, r, v, TTeam, "mine"); len(s.IDs) != 2 {
		t.Fatal(s)
	}
	if _, err := ResolveID(ctx, nil, v, TUser, "mine"); !errors.Is(err, ErrUnknownReference) {
		t.Fatal("mine only on team", err)
	}
	if s, _ := ResolveID(ctx, nil, v, TUser, u); s.IDs[0] != "0a0a0a0a-0000-0000-0000-000000000001" {
		t.Fatal(s)
	}
	if s, err := ResolveID(ctx, r, v, TTeam, "DQ"); err != nil || s.IDs[0] != "id-DQ" {
		t.Fatal(s, err)
	}
	if s, err := ResolveID(ctx, r, v, TTeam, "SEC"); err != nil || !s.Empty || len(s.IDs) != 0 {
		t.Fatal("hidden must be an empty set", s, err)
	}
	if _, err := ResolveID(ctx, fakeRes{"X": RefUnknown}, v, TTeam, "X"); !errors.Is(err, ErrUnknownReference) {
		t.Fatal(err)
	}
	if _, err := ResolveID(ctx, nil, v, TTeam, "DQ"); !errors.Is(err, ErrUnknownReference) {
		t.Fatal(err)
	}
}

func TestResolveIDs(t *testing.T) {
	ctx := context.Background()
	v := Viewer{UserID: "u1"}
	s, err := ResolveIDs(ctx, fakeRes{"A": RefOK}, v, TTeam, []string{"me", "A", "me", "A"})
	if err != nil || len(s.IDs) != 2 {
		t.Fatal(s, err)
	}
	if _, err := ResolveIDs(ctx, fakeRes{"A": RefUnknown}, v, TTeam, []string{"me", "A"}); err == nil {
		t.Fatal("an unresolvable value must fail the list")
	}
	if s, _ := ResolveIDs(ctx, fakeRes{"H": RefHidden}, v, TTeam, []string{"H"}); !s.Empty {
		t.Fatal(s)
	}
}
