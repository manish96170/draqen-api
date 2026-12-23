package billing

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DefaultSeatWeights are the weights of the weighted policy when a workspace sets none (RULE-16): 1, 0.25 and 0.25 seats.
func DefaultSeatWeights() SeatWeights {
	return SeatWeights{"internal": 100, "customer": 25, "guest": 25}
}

// maxWeightUnits bounds a weight to 1000 seats per member.
const maxWeightUnits = 1000 * 100

// maxSeatCount keeps every product of a count and a weight inside int64.
const maxSeatCount = math.MaxInt32

func weightUnits(w SeatWeights, typ string) (Seats, error) {
	v, ok := w[typ]
	if !ok {
		v = DefaultSeatWeights()[typ]
	}
	if v < 0 || v > maxWeightUnits {
		return 0, fmt.Errorf("%w: weight of %s", ErrInvalidInput, typ)
	}
	return Seats(v), nil
}

// ParseWeight converts a decimal string such as "0.5" or "1.25" to hundredths exactly. It rejects a sign, an exponent, more than two decimals
// and a value above 1000.
func ParseWeight(s string) (int64, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || strings.ContainsAny(s, "+-eE ") || (strings.Contains(s, ".") && frac == "") {
		return 0, fmt.Errorf("%w: weight %q", ErrInvalidInput, s)
	}
	w, err := strconv.ParseUint(whole, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: weight %q", ErrInvalidInput, s)
	}
	f := uint64(0)
	if frac != "" {
		if f, err = strconv.ParseUint(frac+strings.Repeat("0", 2-len(frac)), 10, 8); err != nil {
			return 0, fmt.Errorf("%w: weight %q", ErrInvalidInput, s)
		}
	}
	v := int64(w)*100 + int64(f)
	if v > maxWeightUnits {
		return 0, fmt.Errorf("%w: weight %q", ErrInvalidInput, s)
	}
	return v, nil
}

// ParseWeights converts the stored seat_weights json (numbers or strings) to hundredths without a float: the number text is parsed as a decimal.
func ParseWeights(raw []byte) (SeatWeights, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: seat weights", ErrInvalidInput)
	}
	out := SeatWeights{}
	for k, v := range m {
		n, err := ParseWeight(strings.Trim(string(v), `"`))
		if err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, nil
}

// ComputeBillable applies the seat policy to the counts (RULE-16). The weighted sum is exact in hundredths; Quantity is its ceiling, the only
// value sent to the provider. An unknown policy fails closed. Nothing here caps a seat count.
func ComputeBillable(c SeatCounts, policy string, weights SeatWeights) (BillableSeats, error) {
	out := BillableSeats{Counts: c, Policy: policy, Weights: weights}
	n := [3]int64{int64(c.Internal), int64(c.Customer), int64(c.Guest)}
	if n[0] < 0 || n[1] < 0 || n[2] < 0 || n[0] > maxSeatCount || n[1] > maxSeatCount || n[2] > maxSeatCount {
		return out, fmt.Errorf("%w: seat count out of range", ErrInvalidInput)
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
