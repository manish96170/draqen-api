package cycles_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestNewRequiresEveryCollaborator(t *testing.T) {
	e := newEnv(t)
	if _, err := cycles.New(&testkit.DB{}, e.mem, e.ev, nil, nil, e.pol); !errors.Is(err, cycles.ErrBadDeps) {
		t.Fatalf("nil authorizer: %v", err)
	}
	if _, err := cycles.New(&testkit.DB{}, e.mem, nil, e.gate, nil, e.pol); !errors.Is(err, cycles.ErrBadDeps) {
		t.Fatalf("nil events: %v", err)
	}
}

func TestRULE_1_DisabledTeamRefusesCreate(t *testing.T) {
	e := newEnv(t)
	e.pol.byTeam[teamA] = cycles.TeamPolicy{Enabled: false, Location: time.UTC}
	_, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: dd(40), EndsAt: dd(47)})
	if !errors.Is(err, cycles.ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	if len(e.ev.Evs) != 0 || len(e.mem.rows) != 0 {
		t.Fatal("a refused create wrote something")
	}
	// existing cycles stay readable
	e.pol.byTeam[teamA] = cycles.TeamPolicy{Enabled: true, Location: time.UTC}
	c := e.create(t, teamA, 40, 7)
	e.pol.byTeam[teamA] = cycles.TeamPolicy{Enabled: false, Location: time.UTC}
	if _, err := e.svc.Get(e.ctx, e.tx, c.ID); err != nil {
		t.Fatalf("read after disable: %v", err)
	}
}

func TestRULE_2_DatesNormaliseToTeamMidnightAndAreChecked(t *testing.T) {
	e := newEnv(t)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("tzdata")
	}
	e.pol.byTeam[teamA] = cycles.TeamPolicy{Enabled: true, CooldownDays: 2, Location: ny}
	start := time.Date(2026, 3, 2, 15, 30, 0, 0, time.UTC) // 10:30 in New York
	r, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: start, EndsAt: start.AddDate(0, 0, 14)})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Cycle
	if want := time.Date(2026, 3, 2, 5, 0, 0, 0, time.UTC); !c.StartsAt.Equal(want) {
		t.Fatalf("starts_at %v, want local midnight %v", c.StartsAt, want)
	}
	// 2026-03-16 is after the DST change (EDT, UTC-4): the end is again a local midnight.
	if want := time.Date(2026, 3, 16, 4, 0, 0, 0, time.UTC); !c.EndsAt.Equal(want) {
		t.Fatalf("ends_at %v, want %v", c.EndsAt, want)
	}
	if want := time.Date(2026, 3, 18, 4, 0, 0, 0, time.UTC); !c.CooldownEndsAt.Equal(want) {
		t.Fatalf("default cooldown %v, want ends_at + 2 local days %v", c.CooldownEndsAt, want)
	}
	bad := map[string]cycles.CreateInput{
		"end before start":     {TeamID: teamB, StartsAt: dd(50), EndsAt: dd(40)},
		"zero length":          {TeamID: teamB, StartsAt: dd(50), EndsAt: dd(50).Add(time.Hour)},
		"cooldown before end":  {TeamID: teamB, StartsAt: dd(50), EndsAt: dd(60), CooldownEndsAt: ptr(dd(55))},
		"missing starts_at":    {TeamID: teamB, EndsAt: dd(60)},
		"name too long":        {TeamID: teamB, StartsAt: dd(50), EndsAt: dd(60), Name: ptr(string(make([]rune, 121)))},
		"description too long": {TeamID: teamB, StartsAt: dd(50), EndsAt: dd(60), Description: ptr(string(make([]byte, 4001)))},
	}
	for name, in := range bad {
		var fe *cycles.FieldError
		if _, err := e.svc.Create(e.ctx, e.tx, in); !errors.As(err, &fe) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestRULE_3_NumbersAreSequentialPerTeamUnderTheLock(t *testing.T) {
	e := newEnv(t)
	a1, a2 := e.create(t, teamA, 40, 7), e.create(t, teamA, 60, 7)
	b1 := e.create(t, teamB, 40, 7)
	if a1.Number != 1 || a2.Number != 2 || b1.Number != 1 {
		t.Fatalf("numbers %d %d %d", a1.Number, a2.Number, b1.Number)
	}
	if e.mem.locked[teamA] != 2 || e.mem.locked[teamB] != 1 {
		t.Fatalf("team lock taken %v", e.mem.locked)
	}
	if !reflect.DeepEqual(e.ev.types(), []string{"cycle.created", "cycle.created", "cycle.created"}) {
		t.Fatalf("events %v", e.ev.types())
	}
	if e.ev.Evs[0].Scope.TeamID != teamA || e.ev.Evs[2].Scope.TeamID != teamB {
		t.Fatal("event ordering scope is the team")
	}
}

func TestRULE_3_OverlapIncludingCooldownIsRejectedWithTheConflictingCycle(t *testing.T) {
	e := newEnv(t)
	first := e.create(t, teamA, 40, 7)
	r, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: dd(47), EndsAt: dd(54), CooldownEndsAt: ptr(dd(56))})
	if err != nil {
		t.Fatalf("adjacent cycle: %v", err)
	}
	// the second one has a cooldown to day 56, so a cycle starting on day 55 meets it
	var oe *cycles.OverlapError
	_, err = e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: dd(55), EndsAt: dd(62)})
	if !errors.As(err, &oe) || oe.ConflictingID != r.Cycle.ID || !errors.Is(err, cycles.ErrOverlap) {
		t.Fatalf("cooldown overlap: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamA, StartsAt: dd(44), EndsAt: dd(46)}); !errors.As(err, &oe) || oe.ConflictingID != first.ID {
		t.Fatalf("inner overlap: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: teamB, StartsAt: dd(44), EndsAt: dd(46)}); err != nil {
		t.Fatalf("another team is free: %v", err)
	}
	if got := len(e.mem.rows); got != 3 {
		t.Fatalf("rows %d", got)
	}
}

func TestRULE_3_ATakenNumberIsRetriedOnce(t *testing.T) {
	e := newEnv(t)
	e.mem.takeOne = true
	if c := e.create(t, teamA, 40, 7); c.Number != 1 {
		t.Fatalf("number after retry %d", c.Number)
	}
}
