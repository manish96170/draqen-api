package customers

import (
	"encoding/json"
	"math/big"
	"regexp"
)

const (
	CodeWeightsSum   = "weights_sum"
	CodeHealthConfig = "invalid_health_config"
)

var decimalRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,2})(\.[0-9]{1,6})?$`)

// healthDraft is a validated input: exact rationals plus the canonical JSON of the stored columns.
type healthDraft struct {
	cfg                       HealthConfig
	weights, bands, paramsRaw []byte
}

func badField(path, msg string) error { return fieldErr(path, CodeHealthConfig, msg) }

// validateHealthInput checks the PUT body (RULE-31: weights finite in [0,1], sum 1 +- 0.001 else 422 weights_sum; window 7..365; bands 0 <= watch < healthy
// <= 100; known keys only; positive parameters; a valid five-field cron). Weights are exact decimals (no exponent, no float).
func validateHealthInput(in HealthConfigInput) (healthDraft, error) {
	d := healthDraft{cfg: DefaultHealthConfig()}
	d.cfg.Enabled = in.IsEnabled
	if in.WindowDays < 7 || in.WindowDays > 365 {
		return d, badField("window_days", "Between 7 and 365.")
	}
	d.cfg.WindowDays = in.WindowDays
	sum := new(big.Rat)
	for k := range in.Weights {
		if !knownSignal(k) {
			return d, badField("weights."+k, "Unknown signal.")
		}
	}
	for i, name := range SignalNames {
		n, ok := in.Weights[name]
		if !ok || !decimalRe.MatchString(string(n)) {
			return d, badField("weights."+name, "A decimal number between 0 and 1.")
		}
		w := ratOf(string(n))
		if w.Cmp(ratOne) > 0 {
			return d, badField("weights."+name, "A decimal number between 0 and 1.")
		}
		d.cfg.Weights[i] = w
		sum.Add(sum, w)
	}
	if diff := new(big.Rat).Sub(sum, ratOne); diff.Abs(diff).Cmp(big.NewRat(1, 1000)) > 0 {
		return d, fieldErr("weights", CodeWeightsSum, "The weights must sum to 1.0 (tolerance 0.001).")
	}
	b := in.Bands
	if b.WatchMin < 0 || b.HealthyMin > 100 || b.WatchMin >= b.HealthyMin {
		return d, badField("bands", "0 <= watch_min < healthy_min <= 100.")
	}
	d.cfg.Bands = HealthBands(b)
	if in.RecomputeCron != nil {
		if !validCron(*in.RecomputeCron) {
			return d, badField("recompute_cron", "A five-field cron expression.")
		}
		d.cfg.Cron = *in.RecomputeCron
	}
	if err := parseParams(in.SignalParams, &d.cfg.Params); err != nil {
		return d, err
	}
	d.weights = canonWeights(d.cfg.Weights)
	d.bands, _ = json.Marshal(b)
	d.paramsRaw = canonParams(d.cfg.Params)
	return d, nil
}

func knownSignal(k string) bool {
	for _, n := range SignalNames {
		if n == k {
			return true
		}
	}
	return false
}
