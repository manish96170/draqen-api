package billing

import "time"

// TrueupInput is the pure input of Trueup. Q0 is the seat quantity of the period's first invoice in whole seats; Unit is the provider unit price
// in cents (from the subscription mirror, never a constant); Days is N, the number of days of the period.
type TrueupInput struct {
	Days   []SnapDay
	Q0     int
	Unit   int64
	N      int
	Basis  string
	Credit bool
}

// Trueup is RULE-20: amount = round_half_up(unit * sum_d(S_d - Q0) / N), where only S_d > Q0 counts unless Credit nets removed seats too, and a
// negative total is floored at 0. S_d is the end-of-day count (basis eod) or the day peak (basis peak). All arithmetic is integer: seats are in
// hundredths, so the exact ratio is unit * sum / (100 * N), rounded half up (half away from zero; the total is never negative at that point).
func Trueup(in TrueupInput) int64 {
	if in.N <= 0 || in.Unit <= 0 {
		return 0
	}
	q0 := Seats(in.Q0) * SeatUnit
	var sum int64
	for _, d := range in.Days {
		s := d.EOD
		if in.Basis == BasisPeak {
			s = d.Peak
		}
		if s > q0 {
			sum += int64(s - q0)
		} else if in.Credit {
			sum -= int64(q0 - s)
		}
	}
	if sum <= 0 {
		return 0
	}
	num := in.Unit * sum
	den := int64(SeatUnit) * int64(in.N)
	return (2*num + den) / (2 * den)
}

// FillDays returns one SnapDay per day of [start, end). A day without a snapshot repeats the previous day's values; days before the first
// snapshot are valued at q0 whole seats, so a gap never charges.
func FillDays(snaps []SnapDay, start, end time.Time, q0 int) []SnapDay {
	by := map[time.Time]SnapDay{}
	for _, s := range snaps {
		by[s.Day.UTC().Truncate(24*time.Hour)] = s
	}
	cur := SnapDay{EOD: Seats(q0) * SeatUnit, Peak: Seats(q0) * SeatUnit}
	var out []SnapDay
	for d := start.UTC().Truncate(24 * time.Hour); d.Before(end); d = d.AddDate(0, 0, 1) {
		if s, ok := by[d]; ok {
			cur = s
		}
		out = append(out, SnapDay{Day: d, EOD: cur.EOD, Peak: cur.Peak})
	}
	return out
}
