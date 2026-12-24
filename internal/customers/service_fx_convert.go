package customers

import "math/big"

var ten = big.NewInt(10)

func pow10(n int) *big.Int { return new(big.Int).Exp(ten, big.NewInt(int64(n)), nil) }

// Convert turns an amount in minor units of from into minor units of the base (RULE-55): base_major = from_major / rate, rounded half-up to the base
// minor unit, each side with its ISO 4217 exponent. The same currency is the identity. The arithmetic is exact (big.Int), never a float, so no
// amount overflows in the middle; only a result beyond int64 is ErrOverflow. ARR is not negative (RULE-3); a negative input is rounded half away from
// zero so Convert(-x) == -Convert(x). A currency without a rate is ErrNoRate (RULE-56).
func (t Table) Convert(cents int64, from string) (int64, error) {
	if from == t.Base {
		return cents, nil
	}
	r, ok := t.Rates[from]
	if !ok || r.units == nil || r.units.Sign() <= 0 {
		return 0, ErrNoRate
	}
	expFrom, ok := Exponent(from)
	if !ok {
		return 0, ErrNoRate
	}
	expBase, ok := Exponent(t.Base)
	if !ok {
		return 0, ErrNoRate
	}
	n := new(big.Int).SetInt64(cents)
	neg := n.Sign() < 0
	n.Abs(n)
	num := n.Mul(n, pow10(expBase))
	num.Mul(num, rateOne)
	den := pow10(expFrom)
	den.Mul(den, r.units)
	num.Lsh(num, 1).Add(num, den)
	q := num.Div(num, den.Lsh(den, 1))
	if neg {
		q.Neg(q)
	}
	if !q.IsInt64() {
		return 0, ErrOverflow
	}
	return q.Int64(), nil
}
