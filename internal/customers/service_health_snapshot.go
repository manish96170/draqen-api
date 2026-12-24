package customers

import (
	"encoding/json"
	"time"
)

// buildSnapshot is the versioned explain data stored in customers.health_signals: raw values, normalised scores and EFFECTIVE weights (RULE-34).
// No monetary value in v1, so no currency or fx_version.
func buildSnapshot(r HealthResult, windowDays int, at time.Time) json.RawMessage {
	sigs := map[string]ExplainSignalView{}
	for i, s := range r.Signals {
		if !s.Present {
			continue
		}
		v := ExplainSignalView{Value: json.Number(ratText6(s.Value)), Score: json.Number(ratText6(s.Score))}
		if s.Weight != nil {
			v.Weight = json.Number(ratText6(s.Weight))
		} else {
			v.Weight = "0"
		}
		if i == SigCSAT {
			n := json.Number(itoa(int(s.Responses)))
			v.Responses = &n
		}
		sigs[SignalNames[i]] = v
	}
	b, _ := json.Marshal(snapshot{SchemaVersion: 1, ComputedAt: at.UTC().Format(time.RFC3339), WindowDays: windowDays, Signals: sigs, Missing: nonNilStrings(r.Missing)})
	return b
}

func ratText6(r interface{ FloatString(int) string }) string {
	s := r.FloatString(6)
	for len(s) > 1 && s[len(s)-1] == '0' && containsDot(s) {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

func containsDot(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return true
		}
	}
	return false
}
