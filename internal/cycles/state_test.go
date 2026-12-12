package cycles

import (
	"testing"
	"time"
)

func loc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("tzdata %s: %v", name, err)
	}
	return l
}

func at(l *time.Location, y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, l).UTC()
}

func ptr(t time.Time) *time.Time { return &t }

// cycleIn builds a cycle of lenDays days and cooldown days, starting at local midnight of (y,m,d) in l.
func cycleIn(l *time.Location, y int, m time.Month, d, lenDays, cool int) Cycle {
	s := dayStart(l, y, m, d)
	return Cycle{StartsAt: s, EndsAt: AddLocalDays(l, s, lenDays), CooldownEndsAt: AddLocalDays(l, s, lenDays+cool)}
}

func TestComputeStateTable(t *testing.T) {
	utc := time.UTC
	sp, lon, kol := loc(t, "America/Sao_Paulo"), loc(t, "Europe/London"), loc(t, "Asia/Kolkata")
	ny := loc(t, "America/New_York")
	base := cycleIn(utc, 2026, 3, 2, 14, 2) // Mon 2 Mar .. Mon 16 Mar, cooldown to Wed 18 Mar
	done := func(c Cycle, when time.Time) Cycle { c.CompletedAt = ptr(when); return c }
	nyc := cycleIn(ny, 2026, 3, 2, 14, 2)    // spans the US spring-forward on 8 Mar
	lonc := cycleIn(lon, 2026, 3, 23, 7, 1)  // spans the UK spring-forward on 29 Mar
	lonf := cycleIn(lon, 2026, 10, 19, 7, 1) // spans the UK fall-back on 25 Oct
	spc := cycleIn(sp, 2018, 11, 1, 7, 1)    // Sao Paulo midnight 4 Nov 2018 did not exist (DST gap at 00:00)

	cases := []struct {
		name string
		c    Cycle
		now  time.Time
		want State
	}{
		{"1 before start", base, at(utc, 2026, 3, 1, 23, 59), StateUpcoming},
		{"2 exactly at start", base, at(utc, 2026, 3, 2, 0, 0), StateCurrent},
		{"3 mid cycle", base, at(utc, 2026, 3, 9, 12, 0), StateCurrent},
		{"4 last instant before end", base, base.EndsAt.Add(-time.Nanosecond), StateCurrent},
		{"5 exactly at end is cooldown", base, base.EndsAt, StateCooldown},
		{"6 last instant of cooldown", base, base.CooldownEndsAt.Add(-time.Nanosecond), StateCooldown},
		{"7 exactly at cooldown end is completed", base, base.CooldownEndsAt, StateCompleted},
		{"8 manual early complete is completed at once", done(base, at(utc, 2026, 3, 5, 10, 0)), at(utc, 2026, 3, 5, 10, 1), StateCompleted},
		{"9 early complete stays completed through the free days", done(base, at(utc, 2026, 3, 5, 10, 0)), at(utc, 2026, 3, 10, 0, 0), StateCompleted},
		{"10 no cooldown: end equals cooldown end", Cycle{StartsAt: base.StartsAt, EndsAt: base.EndsAt, CooldownEndsAt: base.EndsAt}, base.EndsAt, StateCompleted},
		{"11 DST spring-forward inside cycle (New York): still current after the jump", nyc, at(ny, 2026, 3, 8, 3, 30), StateCurrent},
		{"12 DST spring-forward: ends at the local midnight, not 14*24h", nyc, at(ny, 2026, 3, 15, 23, 59), StateCurrent},
		{"13 DST spring-forward: local midnight of day 15 is cooldown", nyc, at(ny, 2026, 3, 16, 0, 0), StateCooldown},
		{"14 DST London spring-forward week: before local end", lonc, at(lon, 2026, 3, 29, 23, 30), StateCurrent},
		{"15 DST London spring-forward week: at local end", lonc, at(lon, 2026, 3, 30, 0, 0), StateCooldown},
		{"16 DST London fall-back (25 hour day): current during the repeated hour", lonf, at(lon, 2026, 10, 25, 1, 30).Add(time.Hour), StateCurrent},
		{"17 DST London fall-back: cooldown over", lonf, lonf.CooldownEndsAt, StateCompleted},
		{"18 Kolkata has no DST: end at local midnight is 18:30 UTC", cycleIn(kol, 2026, 3, 2, 7, 0), at(utc, 2026, 3, 8, 18, 30), StateCompleted},
		{"19 Kolkata: one minute earlier is current", cycleIn(kol, 2026, 3, 2, 7, 1), at(utc, 2026, 3, 8, 18, 29), StateCurrent},
		{"20 Sao Paulo DST gap at midnight: cycle start is the first instant of the day", spc, at(sp, 2018, 11, 1, 0, 0).Add(-time.Second), StateUpcoming},
		{"21 completed_at wins before start (imported)", done(base, at(utc, 2026, 2, 1, 0, 0)), at(utc, 2026, 2, 20, 0, 0), StateCompleted},
	}
	if len(cases) < 12 {
		t.Fatal("RULE-6 acceptance needs at least 12 cases")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ComputeState(tc.now, tc.c); got != tc.want {
				t.Fatalf("ComputeState = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestLocalDaysAcrossDST(t *testing.T) {
	ny := loc(t, "America/New_York")
	start := dayStart(ny, 2026, 3, 7)
	end := AddLocalDays(ny, start, 3)
	if got := end.Sub(start); got != 71*time.Hour {
		t.Fatalf("3 local days over spring-forward = %v, want 71h", got)
	}
	if l := end.In(ny); l.Hour() != 0 || l.Minute() != 0 || l.Day() != 10 {
		t.Fatalf("end is not local midnight of the 10th: %v", l)
	}
	fall := dayStart(ny, 2026, 10, 31)
	if got := AddLocalDays(ny, fall, 3).Sub(fall); got != 73*time.Hour {
		t.Fatalf("3 local days over fall-back = %v, want 73h", got)
	}
}

func TestLocalMidnightGap(t *testing.T) {
	sp := loc(t, "America/Sao_Paulo")
	got := LocalMidnight(sp, at(sp, 2018, 11, 4, 15, 0)).In(sp)
	if got.Day() != 4 || got.Hour() != 1 {
		t.Fatalf("gap day starts at %v, want 01:00 on the 4th", got)
	}
}

func TestEditableDeletable(t *testing.T) {
	for s, want := range map[State]bool{StateUpcoming: true, StateCurrent: true, StateCooldown: false, StateCompleted: false} {
		if Editable(s) != want {
			t.Errorf("Editable(%s) != %v", s, want)
		}
	}
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if !Deletable(now, Cycle{StartsAt: now.Add(time.Second)}) || Deletable(now, Cycle{StartsAt: now}) {
		t.Error("Deletable must be starts_at > now")
	}
}
