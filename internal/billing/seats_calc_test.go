package billing_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

func seatDays(eod ...float64) []billing.SnapDay {
	out := make([]billing.SnapDay, len(eod))
	for i, v := range eod {
		s := billing.Seats(math.Round(v * 100))
		out[i] = billing.SnapDay{Day: time.Date(2026, 11, 1+i, 0, 0, 0, 0, time.UTC), EOD: s, Peak: s}
	}
	return out
}

func rep(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func peaked(d []billing.SnapDay, i int, peak float64) []billing.SnapDay {
	d[i].Peak = billing.Seats(math.Round(peak * 100))
	return d
}

func TestTrueupGolden(t *testing.T) {
	mix := append(rep(6, 10), append(rep(4, 10), rep(5, 10)...)...)
	cases := []struct {
		name   string
		days   []billing.SnapDay
		q0     int
		unit   int64
		basis  string
		credit bool
		want   int64
	}{
		{"nothing changed", seatDays(rep(5, 30)...), 5, 1000, "eod", false, 0},
		{"add 3 days of 30", seatDays(append(rep(5, 27), rep(6, 3)...)...), 5, 1000, "eod", false, 100},
		{"add a full month of one seat", seatDays(rep(6, 30)...), 5, 1000, "eod", false, 1000},
		{"remove only, credit off", seatDays(rep(4, 30)...), 5, 1000, "eod", false, 0},
		{"remove only, credit on is floored at 0", seatDays(rep(4, 30)...), 5, 1000, "eod", true, 0},
		{"add then remove, credit off", seatDays(mix...), 5, 1000, "eod", false, 333},
		{"add then remove, credit on nets to 0", seatDays(mix...), 5, 1000, "eod", true, 0},
		{"credit on, adds exceed removals", seatDays(append(rep(7, 10), rep(4, 10)...)...), 5, 3000, "eod", true, 1500},
		{"same day add and remove nets zero on eod", peaked(seatDays(rep(5, 30)...), 3, 6), 5, 1000, "eod", false, 0},
		{"same day add and remove under peak basis", peaked(seatDays(rep(5, 30)...), 3, 6), 5, 1000, "peak", false, 33},
		{"28 day month", seatDays(append(rep(5, 14), rep(6, 14)...)...), 5, 1000, "eod", false, 500},
		{"31 day month", seatDays(append(rep(5, 21), rep(8, 10)...)...), 5, 1000, "eod", false, 968},
		{"half rounds up (0.5)", seatDays(append(rep(5, 29), 6)...), 5, 15, "eod", false, 1},
		{"half rounds up (1.5)", seatDays(append(rep(5, 29), 6)...), 5, 45, "eod", false, 2},
		{"below half rounds down", seatDays(append(rep(5, 29), 6)...), 5, 14, "eod", false, 0},
		{"weighted fraction, half", seatDays(append(rep(5, 26), rep(5.25, 4)...)...), 5, 15, "eod", false, 1},
		{"zero unit price", seatDays(rep(9, 30)...), 5, 0, "eod", false, 0},
		{"no days", nil, 5, 1000, "eod", false, 0},
	}
	for _, c := range cases {
		n := len(c.days)
		if got, err := billing.Trueup(billing.TrueupInput{Days: c.days, Q0: c.q0, Unit: c.unit, N: n, Basis: c.basis, Credit: c.credit}); got != c.want || err != nil {
			t.Errorf("%s: got %d want %d err %v", c.name, got, c.want, err)
		}
	}
}

func TestTrueupRejectsBadPeriod(t *testing.T) {
	if got, err := billing.Trueup(billing.TrueupInput{Days: seatDays(6), Q0: 5, Unit: 1000, N: 0}); got != 0 || err != nil {
		t.Fatal("N=0 must give 0")
	}
	for _, in := range []billing.TrueupInput{{N: 1, Unit: -1}, {N: -1, Unit: 1}, {N: 1, Unit: 1, Q0: -1}} {
		if _, err := billing.Trueup(in); !errors.Is(err, billing.ErrInvalidInput) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
}

func TestFillDays(t *testing.T) {
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	got := billing.FillDays(seatDays(7), start.AddDate(0, 0, 3), start.AddDate(0, 0, 6), 5)
	if len(got) != 3 || got[0].EOD != 500 {
		t.Fatalf("days before the first snapshot are q0: %+v", got)
	}
	snap := []billing.SnapDay{{Day: start.AddDate(0, 0, 1), EOD: 800, Peak: 900}}
	got = billing.FillDays(snap, start, start.AddDate(0, 0, 4), 5)
	if got[0].EOD != 500 || got[1].EOD != 800 || got[2].EOD != 800 || got[3].Peak != 900 {
		t.Fatalf("a gap carries the last snapshot: %+v", got)
	}
}

func TestComputeBillable(t *testing.T) {
	c := billing.SeatCounts{Internal: 3, Customer: 2, Guest: 3}
	cases := []struct {
		policy string
		seats  billing.Seats
		qty    int
	}{{billing.PolicyAllActiveHumans, 800, 8}, {billing.PolicyInternalOnly, 300, 3}, {billing.PolicyWeighted, 425, 5}}
	for _, k := range cases {
		b, err := billing.ComputeBillable(c, k.policy, nil)
		if err != nil || b.Seats != k.seats || b.Quantity != k.qty {
			t.Errorf("%s: %+v %v", k.policy, b, err)
		}
	}
	b, _ := billing.ComputeBillable(billing.SeatCounts{Internal: 1, Customer: 1}, billing.PolicyWeighted, nil)
	if b.Seats != 125 || b.Quantity != 2 {
		t.Fatalf("decimal is stored, ceil is sent: %+v", b)
	}
	if _, err := billing.ComputeBillable(c, "bogus", nil); err == nil {
		t.Fatal("unknown policy must fail closed")
	}
	if _, err := billing.ComputeBillable(c, billing.PolicyWeighted, billing.SeatWeights{"guest": -1}); err == nil {
		t.Fatal("NaN weight must fail")
	}
	big, err := billing.ComputeBillable(billing.SeatCounts{Internal: 1_000_000}, billing.PolicyAllActiveHumans, nil)
	if err != nil || big.Quantity != 1_000_000 {
		t.Fatalf("no seat cap: %+v %v", big, err)
	}
}
