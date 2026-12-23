package billing

import (
	"fmt"
	"math"
)

// DefaultSeatWeights are the weights of the weighted policy when a workspace sets none (RULE-16).
func DefaultSeatWeights() map[string]float64 {
	return map[string]float64{"internal": 1, "customer": 0.25, "guest": 0.25}
}

func weightUnits(w map[string]float64, typ string) (Seats, error) {
	v, ok := w[typ]
	if !ok {
		v = DefaultSeatWeights()[typ]
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1000 {
		return 0, fmt.Errorf("%w: weight of %s", ErrInvalidInput, typ)
	}
	return Seats(math.Round(v * 100)), nil
}

// ComputeBillable applies the seat policy to the counts (RULE-16). The weighted sum is exact in hundredths; Quantity is its ceiling, the only
// value sent to the provider. An unknown policy fails closed. Nothing here caps a seat count.
func ComputeBillable(c SeatCounts, policy string, weights map[string]float64) (BillableSeats, error) {
	out := BillableSeats{Counts: c, Policy: policy, Weights: weights}
	n := [3]int64{int64(c.Internal), int64(c.Customer), int64(c.Guest)}
	if n[0] < 0 || n[1] < 0 || n[2] < 0 {
		return out, fmt.Errorf("%w: negative seat count", ErrInvalidInput)
	}
	switch policy {
	case PolicyAllActiveHumans:
		out.Seats = Seats(n[0]+n[1]+n[2]) * SeatUnit
	case PolicyInternalOnly:
		out.Seats = Seats(n[0]) * SeatUnit
	case PolicyWeighted:
		if weights == nil {
			out.Weights = DefaultSeatWeights()
		}
		for i, typ := range [3]string{"internal", "customer", "guest"} {
			u, err := weightUnits(out.Weights, typ)
			if err != nil {
				return out, err
			}
			out.Seats += u * Seats(n[i])
		}
	default:
		return out, fmt.Errorf("%w: seat policy %q", ErrInvalidInput, policy)
	}
	q, err := Quantity(out.Seats)
	if err != nil {
		return out, err
	}
	out.Quantity = q
	return out, nil
}

// Quantity is the whole-seat count sent to the provider: the ceiling of s, bounded to int32.
func Quantity(s Seats) (int, error) {
	q := (int64(s) + int64(SeatUnit) - 1) / int64(SeatUnit)
	if q < 0 || q > math.MaxInt32 {
		return 0, fmt.Errorf("%w: seat quantity out of range", ErrInvalidInput)
	}
	return int(q), nil
}
