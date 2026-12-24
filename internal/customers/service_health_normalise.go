package customers

import "math/big"

var (
	ratZero = new(big.Rat)
	ratOne  = big.NewRat(1, 1)
)

// clamp01 limits r to [0, 1].
func clamp01(r *big.Rat) *big.Rat {
	switch {
	case r.Cmp(ratZero) < 0:
		return new(big.Rat)
	case r.Cmp(ratOne) > 0:
		return big.NewRat(1, 1)
	}
	return new(big.Rat).Set(r)
}

// badScore is clamp(1 - value/bad_at): 1 at zero, 0 at bad_at and beyond.
func badScore(value *big.Rat, badAt *big.Rat) *big.Rat {
	q := new(big.Rat).Quo(value, badAt)
	return new(big.Rat).Sub(ratOne, clamp01(q))
}

// normCount is the normaliser of the two count signals (open escalations, SLA breaches).
func normCount(n int64, badAt *big.Rat) *big.Rat { return badScore(new(big.Rat).SetInt64(n), badAt) }

// normCSAT maps an average of 1..5 to (avg-1)/4, clamped.
func normCSAT(avg *big.Rat) *big.Rat {
	s := new(big.Rat).Sub(avg, ratOne)
	return clamp01(s.Quo(s, big.NewRat(4, 1)))
}

// trendValue is (recent - prior) / greatest(prior, 1) (F14 8.3).
func trendValue(recent, prior int64) *big.Rat {
	d := new(big.Rat).SetInt64(recent - prior)
	return d.Quo(d, new(big.Rat).SetInt64(max(prior, 1)))
}

// normTrend is clamp(1 - clamp(trend/bad_at)): a falling or flat volume scores 1.
func normTrend(trend, badAt *big.Rat) *big.Rat { return badScore(trend, badAt) }

// roundHalfUp rounds a non-negative rational to the nearest integer, a tie going up (RULE-31 says only `round`: half-up is the module's choice, as in the
// FX conversion).
func roundHalfUp(r *big.Rat) int {
	n := new(big.Int).Mul(r.Num(), big.NewInt(2))
	n.Add(n, r.Denom())
	n.Quo(n, new(big.Int).Mul(r.Denom(), big.NewInt(2)))
	return int(n.Int64())
}
