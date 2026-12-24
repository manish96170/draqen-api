package customers

import "math/big"

// Evaluate is RULE-31 as a pure function: normalise the four signals, drop the one without data (csat below min_responses), renormalise the weights
// over the rest and round half-up. The score is nil with fewer than two computable signals or a zero total weight.
func Evaluate(cfg HealthConfig, in HealthInputs) HealthResult {
	var r HealthResult
	r.Signals[SigEscalations] = SignalResult{Present: true, Value: new(big.Rat).SetInt64(in.Escalations), Score: normCount(in.Escalations, cfg.Params.BadAt[SigEscalations])}
	r.Signals[SigBreaches] = SignalResult{Present: true, Value: new(big.Rat).SetInt64(in.Breaches), Score: normCount(in.Breaches, cfg.Params.BadAt[SigBreaches])}
	if in.CSATAvg != nil && in.CSATCount >= int64(cfg.Params.MinResponses) && in.CSATCount > 0 {
		r.Signals[SigCSAT] = SignalResult{Present: true, Value: new(big.Rat).Set(in.CSATAvg), Score: normCSAT(in.CSATAvg), Responses: in.CSATCount}
	} else {
		r.Missing = []string{SignalNames[SigCSAT]}
	}
	tv := trendValue(in.Recent, in.Prior)
	r.Signals[SigTrend] = SignalResult{Present: true, Value: tv, Score: normTrend(tv, cfg.Params.BadAt[SigTrend])}
	combine(cfg.Weights, &r)
	return r
}

// combine sets the effective weights and the score of r from its present signals.
func combine(weights [numSignals]*big.Rat, r *HealthResult) {
	total, n := new(big.Rat), 0
	for i, s := range r.Signals {
		if s.Present {
			total.Add(total, weights[i])
			n++
		}
	}
	if n < 2 || total.Sign() <= 0 {
		r.Score = nil
		return
	}
	sum := new(big.Rat)
	for i := range r.Signals {
		s := &r.Signals[i]
		if !s.Present {
			continue
		}
		s.Weight = new(big.Rat).Quo(weights[i], total)
		sum.Add(sum, new(big.Rat).Mul(s.Weight, s.Score))
	}
	score := roundHalfUp(sum.Mul(sum, big.NewRat(100, 1)))
	r.Score = &score
}
