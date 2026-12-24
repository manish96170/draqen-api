package filter

import (
	"testing"
	"time"
)

// Validate accepts and the resolved year is in [1, 9999] <=> resolution accepts; the rejected class is filter.bad_duration.
func TestResolveRangeBound(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	for _, in := range []string{"P9999999999D", "PT9999999999H", "P9999999999M", "P9999999999W", "-P9999999999D", "-PT9999999999H", "-P9999999999M", "-P9999999999W"} {
		_, err := ResolveDate(in, RelCtx{Now: now})
		if err != ErrBadDuration {
			t.Errorf("%q: %v", in, err)
		}
	}
	for _, in := range []string{"P100Y1D", "P1201M", "P100Y", "-P100Y"} {
		if _, err := ResolveDate(in, RelCtx{Now: now}); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	edge := time.Date(9999, 12, 30, 12, 0, 0, 0, time.UTC)
	if v, err := ResolveDate("P1D", RelCtx{Now: edge}); err != nil || v.Date != "9999-12-31" {
		t.Errorf("9999-12-31: %v %v", v, err)
	}
	if _, err := ResolveDate("P2D", RelCtx{Now: edge}); err != ErrBadDuration {
		t.Errorf("10000-01-01: %v", err)
	}
	if _, err := ResolveDate("-P1D", RelCtx{Now: time.Date(1, 1, 1, 12, 0, 0, 0, time.UTC)}); err != ErrBadDuration {
		t.Errorf("year 0: %v", err)
	}
}

// The consistency table: for these, Validate accepts <=> resolution accepts, except the named class (Validate accepts, the result is out of year range).
func TestDurationConsistentWithValidateClass(t *testing.T) {
	for _, in := range []string{"P9999999999D", "PT9999999999H"} {
		if !validateDuration(in) || resolvable(in) {
			t.Errorf("%q: expected Validate accepts and resolution bad_duration", in)
		}
	}
}
