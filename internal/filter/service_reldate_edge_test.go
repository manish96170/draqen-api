package filter

import (
	"encoding/json"
	"math/rand"
	"strconv"
	"testing"
	"time"
)

func TestResolveDateZoneEdges(t *testing.T) {
	zones := []string{"Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Kolkata", "America/New_York", "UTC"}
	hi := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	lo := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, z := range zones {
		loc, err := time.LoadLocation(z)
		if err != nil {
			t.Fatal(err)
		}
		_, off := hi.In(loc).Zone()
		_, offLo := lo.In(loc).Zone()
		for _, v := range []string{"P0D", "-P0D", "PT0S", "P1D", "-P1D"} {
			for _, now := range []time.Time{hi, lo, hi.Add(-48 * time.Hour), lo.Add(48 * time.Hour)} {
				got, err := ResolveDate(v, RelCtx{Now: now, TZ: loc})
				if err != nil {
					if err != ErrBadDuration {
						t.Fatalf("%s %s %v: %v", z, v, now, err)
					}
					continue
				}
				checkInRange(t, got, z+" "+v)
			}
		}
		for _, v := range []string{"P0D", "PT0S"} {
			_, err := ResolveDate(v, RelCtx{Now: hi, TZ: loc})
			if (off > 0) != (err == ErrBadDuration) {
				t.Errorf("%s %s at 9999-12-31T23:59:59Z: off=%d err=%v", z, v, off, err)
			}
			_, err = ResolveDate(v, RelCtx{Now: lo, TZ: loc})
			if (offLo != 0) != (err == ErrBadDuration) {
				t.Errorf("%s %s at 0001-01-01T00:00:00Z: off=%d err=%v", z, v, offLo, err)
			}
		}
	}
	kol, _ := time.LoadLocation("Asia/Kolkata")
	if _, err := ResolveDate("P0D", RelCtx{Now: time.Date(9999, 12, 31, 22, 0, 0, 0, time.UTC), TZ: kol}); err != ErrBadDuration {
		t.Errorf("kolkata today: %v", err)
	}
	if _, err := ResolveDate("0000-12-31", RelCtx{}); err != ErrBadDate {
		t.Errorf("year 0 date: %v", err)
	}
	if _, err := ResolveDate("9999-12-31", RelCtx{}); err != nil {
		t.Errorf("9999-12-31: %v", err)
	}
}

func indepYear(t time.Time) bool {
	y, err := strconv.Atoi(t.Format("2006"))
	return err == nil && y >= 1 && y <= 9999
}

func checkInRange(t *testing.T, v DateValue, what string) {
	t.Helper()
	d, err := time.Parse(time.DateOnly, v.Date)
	if err != nil || len(v.Date) != 10 || !indepYear(d) || !indepYear(v.Instant) || !indepYear(v.DayStart) {
		t.Fatalf("%s: out of range %+v (%v)", what, v, err)
	}
	if _, err := json.Marshal([]any{v.Date, v.Instant, v.DayStart}); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func TestResolveDateAlwaysInRange(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	zones := []string{"Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Kolkata", "America/New_York", "Europe/London"}
	durs := []string{"P0D", "P1D", "-P1D", "P1M", "-P1M", "PT5H", "-PT5H", "P100Y", "-P100Y", "P100Y1D", "P9999999999D", "-P9999999999M"}
	for i := 0; i < 5000; i++ {
		loc, _ := time.LoadLocation(zones[r.Intn(len(zones))])
		var now time.Time
		switch r.Intn(3) {
		case 0:
			now = time.Date(9999, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.Int63n(172800)) * time.Second)
		case 1:
			now = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.Int63n(172800)) * time.Second)
		default:
			now = time.Date(1+r.Intn(9999), time.Month(1+r.Intn(12)), 1+r.Intn(28), r.Intn(24), 0, 0, 0, time.UTC)
		}
		v := durs[r.Intn(len(durs))]
		got, err := ResolveDate(v, RelCtx{Now: now, TZ: loc})
		if err != nil {
			if err != ErrBadDuration {
				t.Fatalf("%s %v: %v", v, now, err)
			}
			continue
		}
		checkInRange(t, got, v)
	}
}

func TestResolveDateShapeFirst(t *testing.T) {
	now := RelCtx{Now: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}
	for _, v := range []string{"10000-01-01", "0000-12-31", "99999-01-01", "-0001-01-01", "+2026-01-01", "0000-01-01T00:00:00Z", "10000-01-01T00:00:00Z", "2026-02-30"} {
		if _, err := ResolveDate(v, now); err != ErrBadDate {
			t.Errorf("%q: %v, want bad_value", v, err)
		}
	}
	for _, v := range []string{"2026-12-24", "9999-12-31", "1d", "-2w", "+3d", "P1D", "-P1D", "2026-12-24T10:00:00Z"} {
		if _, err := ResolveDate(v, now); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{"1x", "P", "2026-W52", "-"} {
		if _, err := ResolveDate(v, now); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}
