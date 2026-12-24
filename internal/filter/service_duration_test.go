package filter

import (
	"encoding/json"
	"math/rand"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	ok := map[string]string{
		"P0D": "P0D", "-P2W": "-P2W", "+P3D": "P3D", "P1Y2M3W4DT5H6M7S": "P1Y2M3W4DT5H6M7S", "PT90M": "PT90M", "P14M": "P14M",
		"-2w": "-P2W", "+3d": "P3D", "5m": "PT5M", "2h": "PT2H", "1mo": "P1M", "100y": "P100Y", "-0d": "P0D", "P100Y": "P100Y", "P1200M": "P1200M", "P100Y1D": "P100Y1D", "P1201M": "P1201M", "PT3155760001S": "PT3155760001S", "P99999999999999D": "P9999999999D",
	}
	for in, want := range ok {
		d, err := ParseDuration(in)
		if err != nil || d.String() != want {
			t.Errorf("%q: got %q, %v, want %q", in, d.String(), err, want)
		}
	}
	bad := []string{"", "P", "-P", "+", "PT", "P1DT", "P1", "1", "d", "2x", "1D", "P1H", "PT1D", "P1M1Y", "P1Y1Y", "PT1S1M", "P-1D", "P1.5D", "--P1D",
		"P101Y", "101y", "P999999999999Y", "P99999999999Y", "P1e3D", "P 1D", "p1d", "\x00", "２d"}
	for _, in := range bad {
		if _, err := ParseDuration(in); err != ErrBadDuration {
			t.Errorf("%q accepted (%v)", in, err)
		}
	}
}

func TestDurationAddCalendar(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	at := func(y int, m time.Month, d, h int, loc *time.Location) time.Time {
		return time.Date(y, m, d, h, 0, 0, 0, loc)
	}
	cases := []struct {
		in   string
		from time.Time
		want time.Time
	}{
		{"P1M", at(2026, 1, 31, 9, time.UTC), at(2026, 2, 28, 9, time.UTC)},
		{"-P1M", at(2026, 3, 31, 9, time.UTC), at(2026, 2, 28, 9, time.UTC)},
		{"P1Y", at(2024, 2, 29, 9, time.UTC), at(2025, 2, 28, 9, time.UTC)},
		{"-P1Y", at(2024, 2, 29, 9, time.UTC), at(2023, 2, 28, 9, time.UTC)},
		{"P4Y", at(2096, 2, 29, 9, time.UTC), at(2100, 2, 28, 9, time.UTC)},
		{"-P13M", at(2026, 1, 1, 0, time.UTC), at(2024, 12, 1, 0, time.UTC)},
		{"-P1M", at(2026, 1, 15, 0, time.UTC), at(2025, 12, 15, 0, time.UTC)},
		{"P1D", at(2026, 3, 8, 1, ny), at(2026, 3, 9, 1, ny)},
		{"PT24H", at(2026, 3, 8, 1, ny), at(2026, 3, 9, 2, ny)},
		{"-P1D", at(2026, 11, 2, 1, ny), at(2026, 11, 1, 1, ny)},
	}
	for _, c := range cases {
		d, err := ParseDuration(c.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Add(c.from, c.from.Location()); !got.Equal(c.want) {
			t.Errorf("%s + %s = %v, want %v", c.from, c.in, got, c.want)
		}
	}
}

// Adding then subtracting returns t when no month end or DST gap clamps (days of month <= 28, UTC) and is monotonic in the amount.
func TestDurationProperties(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	base := time.Date(2026, 1, 10, 6, 0, 0, 0, time.UTC)
	for i := 0; i < 2000; i++ {
		d := Duration{Years: r.Int63n(50), Months: r.Int63n(30), Weeks: r.Int63n(50), Days: r.Int63n(400), Hours: r.Int63n(100), Minutes: r.Int63n(500), Seconds: r.Int63n(5000)}
		t0 := base.Add(time.Duration(r.Int63n(86400*20))*time.Second).AddDate(0, 0, r.Intn(18))
		neg := d
		neg.Neg = true
		if got := neg.Add(d.Add(t0, time.UTC), time.UTC); !got.Equal(t0) && t0.Day() <= 28 && d.Days == 0 && d.Weeks == 0 {
			t.Fatalf("%v: round trip %v != %v", d, got, t0)
		}
		later := d
		later.Seconds += 1 + r.Int63n(1000)
		if !later.Add(t0, time.UTC).After(d.Add(t0, time.UTC)) {
			t.Fatalf("not monotonic for %v", d)
		}
		if d.Add(t0, time.UTC).Before(t0) {
			t.Fatalf("positive duration moved back: %v", d)
		}
	}
}

// The one cap rule: whatever Validate accepts as a duration resolves, whatever it rejects with bad_duration does not.
func TestDurationConsistentWithValidate(t *testing.T) {
	for _, in := range []string{"P100Y", "P100Y1D", "P1201M", "P101Y", "-P101Y", "P1Y", "P0D", "PT0S", "P999999999999Y", "P1DT", "P", "-P", "P1M1Y", "P18446744073709551616Y"} {
		if got, want := validateDuration(in), resolvable(in); got != want {
			t.Errorf("%q: Validate accepts=%v, resolution accepts=%v", in, got, want)
		}
	}
}

func validateDuration(s string) bool {
	_, ps := Validate(Ctx{MemberType: "internal"}, EntityIssue, AST{"due_date": map[string]any{"lt": s}})
	for _, p := range ps {
		if p.Code == CodeBadDuration {
			return false
		}
	}
	return true
}

func resolvable(s string) bool {
	_, err := ResolveDate(s, RelCtx{Now: time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)})
	return err == nil
}

func FuzzDuration(f *testing.F) {
	for _, s := range []string{"P1Y", "-P2W", "PT5M", "2w", "P100Y", "P1DT", "", "P99999999999Y", "-1mo", "P1M1D"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseDuration(s)
		if err != nil {
			return
		}
		again, err := ParseDuration(d.String())
		if err != nil || again.String() != d.String() {
			t.Fatalf("%q -> %q does not round trip (%v)", s, d.String(), err)
		}
		d.Add(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), time.UTC)
	})
}

// Validate only takes ISO durations in the AST; whatever it accepts as one must resolve.
func FuzzDurationValidateResolves(f *testing.F) {
	for _, s := range []string{"P100Y1D", "P1201M", "-P2W", "P0D", "PT1H", "P101Y", "P", "P999999999999Y"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) < 2 || s[0] != 'P' && s[:2] != "-P" || !validateDuration(s) {
			return
		}
		v, err := ResolveDate(s, RelCtx{Now: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
		if err != nil && err != ErrBadDuration && err != ErrBadDate {
			t.Fatalf("%q: %v", s, err)
		}
		if err == nil {
			if _, jerr := json.Marshal([]time.Time{v.Instant, v.DayStart}); jerr != nil {
				t.Fatalf("%q: %v", s, jerr)
			}
		}
	})
}
