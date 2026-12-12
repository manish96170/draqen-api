package releases_test

import (
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/releases"
)

var t0 = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)

// RULE-24 as a table: every ordered pair of states, allowed or not. A state to itself is no change and never an edge.
func TestStateMachineTable(t *testing.T) {
	P, I, R, A := releases.StatePlanned, releases.StateInProgress, releases.StateReleased, releases.StateArchived
	allowed := map[[2]releases.State]bool{
		{P, I}: true, {I, R}: true, {R, A}: true, // the forward path
		{P, R}: true, // direct release
		{R, I}: true, // reopen
		{A, R}: true, // unarchive restores released
	}
	for _, from := range []releases.State{P, I, R, A} {
		for _, to := range []releases.State{P, I, R, A} {
			want := allowed[[2]releases.State{from, to}]
			if got := releases.CanTransition(from, to); got != want {
				t.Errorf("%s -> %s: CanTransition %v, want %v", from, to, got, want)
			}
			_, err := releases.ApplyTransition(t0, releases.Version{State: from}, to)
			if want != (err == nil) || (!want && !errors.Is(err, releases.ErrInvalidTransition)) {
				t.Errorf("%s -> %s: ApplyTransition error %v, allowed %v", from, to, err, want)
			}
		}
	}
	if _, err := releases.ApplyTransition(t0, releases.Version{State: P}, "bogus"); !errors.Is(err, releases.ErrInvalidTransition) {
		t.Errorf("unknown target state: %v", err)
	}
}

func TestTransitionEffects(t *testing.T) {
	cases := []struct {
		name          string
		from, to      releases.State
		wantReleased  string // "stamp", "clear" or ""
		wantArchived  string
		releasedEvent bool
	}{
		{"release stamps released_at", releases.StateInProgress, releases.StateReleased, "stamp", "", true},
		{"direct release stamps", releases.StatePlanned, releases.StateReleased, "stamp", "", true},
		{"reopen clears released_at", releases.StateReleased, releases.StateInProgress, "clear", "", false},
		{"archive stamps archived_at", releases.StateReleased, releases.StateArchived, "", "stamp", false},
		{"unarchive clears archived_at, keeps released_at", releases.StateArchived, releases.StateReleased, "", "clear", false},
		{"start touches nothing", releases.StatePlanned, releases.StateInProgress, "", "", false},
	}
	for _, c := range cases {
		sc, err := releases.ApplyTransition(t0, releases.Version{State: c.from}, c.to)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := effect(sc.ReleasedAt); got != c.wantReleased {
			t.Errorf("%s: released_at %q, want %q", c.name, got, c.wantReleased)
		}
		if got := effect(sc.ArchivedAt); got != c.wantArchived {
			t.Errorf("%s: archived_at %q, want %q", c.name, got, c.wantArchived)
		}
		if sc.Released != c.releasedEvent || sc.To != c.to {
			t.Errorf("%s: %+v", c.name, sc)
		}
		if sc.ReleasedAt.Val != nil && !sc.ReleasedAt.Val.Equal(t0) {
			t.Errorf("%s: stamped %v, want now", c.name, sc.ReleasedAt.Val)
		}
	}
}

func effect(o releases.Opt[time.Time]) string {
	switch {
	case !o.Set:
		return ""
	case o.Val == nil:
		return "clear"
	}
	return "stamp"
}

func TestSyncedVersionKeepsItsSourceState(t *testing.T) {
	_, err := releases.ApplyTransition(t0, releases.Version{State: releases.StatePlanned, Origin: "synced"}, releases.StateReleased)
	if !errors.Is(err, releases.ErrSyncedReadonly) {
		t.Fatalf("synced: %v", err)
	}
	if _, err := releases.ApplyTransition(t0, releases.Version{State: releases.StatePlanned, Origin: "imported"}, releases.StateReleased); err != nil {
		t.Fatalf("imported: %v", err)
	}
}
