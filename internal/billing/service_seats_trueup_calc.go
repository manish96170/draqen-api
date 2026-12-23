package billing

import (
	"fmt"
	"math/big"
	"time"
)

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
// negative total is floored at 0. S_d is the end-of-day count (basis eod) or the day peak (basis peak). All arithmetic is exact: seats are in
// hundredths and the sums run in math/big, so the ratio is unit * sum / (100 * N), rounded half up (the total is never negative at that point).
// A result that does not fit int64 cents, a negative unit, N or Q0 is an error (ErrInvalidInput); unit 0 or N 0 give 0.
func Trueup(in TrueupInput) (int64, error) {
	if in.N < 0 || in.Unit < 0 || in.Q0 < 0 {
		return 0, fmt.Errorf("%w: negative true-up input", ErrInvalidInput)
	}
	if in.N == 0 || in.Unit == 0 {
		return 0, nil
	}
	q0 := new(big.Int).Mul(big.NewInt(int64(in.Q0)), big.NewInt(int64(SeatUnit)))
	sum, diff := new(big.Int), new(big.Int)
	for _, d := range in.Days {
		s := d.EOD
		if in.Basis == BasisPeak {
			s = d.Peak
		}
		diff.Sub(big.NewInt(int64(s)), q0)
		if diff.Sign() > 0 || in.Credit {
			sum.Add(sum, diff)
		}
	}
	if sum.Sign() <= 0 {
		return 0, nil
	}
	num := sum.Mul(sum, big.NewInt(in.Unit))
	den := new(big.Int).Mul(big.NewInt(int64(SeatUnit)), big.NewInt(int64(in.N)))
	num.Lsh(num, 1).Add(num, den)
	den.Lsh(den, 1)
	out := num.Quo(num, den)
	if !out.IsInt64() {
		return 0, fmt.Errorf("%w: true-up amount does not fit in int64 cents", ErrInvalidInput)
	}
	return out.Int64(), nil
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
