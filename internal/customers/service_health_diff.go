package customers

import (
	"bytes"
	"math/big"
	"strconv"
)

func itoa(n int) string { return strconv.Itoa(n) }

func sameRats(a, b [numSignals]*big.Rat) bool {
	for i := range a {
		if a[i] == nil || b[i] == nil || a[i].Cmp(b[i]) != 0 {
			return false
		}
	}
	return true
}

func sameParams(a, b HealthParams) bool {
	if a.MinResponses != b.MinResponses {
		return false
	}
	for i := range a.BadAt {
		if (a.BadAt[i] == nil) != (b.BadAt[i] == nil) || a.BadAt[i] != nil && a.BadAt[i].Cmp(b.BadAt[i]) != 0 {
			return false
		}
	}
	return true
}

// changedHealth names the changed fields (never values).
func changedHealth(old StoredHealthConfig, d healthDraft) []string {
	o, n := old.Config, d.cfg
	var out []string
	add := func(cond bool, name string) {
		if cond {
			out = append(out, name)
		}
	}
	add(o.Enabled != n.Enabled, "is_enabled")
	add(o.WindowDays != n.WindowDays, "window_days")
	add(!sameRats(o.Weights, n.Weights), "weights")
	add(o.Bands != n.Bands, "bands")
	add(!sameParams(o.Params, n.Params), "signal_params")
	add(o.Cron != n.Cron, "recompute_cron")
	return out
}

func sameHealth(old StoredHealthConfig, d healthDraft) bool {
	return old.Config.Version > 0 && len(changedHealth(old, d)) == 0 && bytes.Equal(canonParams(old.Config.Params), canonParams(d.cfg.Params))
}
