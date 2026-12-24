package customers

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
)

// parseParams reads signal_params (R-F14-7): {"v":1,"open_escalations":{"bad_at":n},"sla_breaches":{"bad_at":n},"csat":{"min_responses":n},
// "ticket_volume_trend":{"bad_at":n}}; absent keys keep the default, unknown keys are refused, numbers must be positive decimals.
func parseParams(raw json.RawMessage, p *HealthParams) error {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var top map[string]json.RawMessage
	if dec.Decode(&top) != nil || dec.More() {
		return badField("signal_params", "An object.")
	}
	for k, v := range top {
		switch k {
		case "v":
			if string(v) != "1" {
				return badField("signal_params.v", "Only version 1.")
			}
		case SignalNames[SigEscalations], SignalNames[SigBreaches], SignalNames[SigTrend]:
			i := indexOf(k)
			x, err := paramNumber(k, "bad_at", v, false)
			if err != nil {
				return err
			}
			p.BadAt[i] = x
		case SignalNames[SigCSAT]:
			x, err := paramNumber(k, "min_responses", v, true)
			if err != nil {
				return err
			}
			p.MinResponses = int(x.Num().Int64())
		default:
			return badField("signal_params."+k, "Unknown signal.")
		}
	}
	return nil
}

func indexOf(name string) int {
	for i, n := range SignalNames {
		if n == name {
			return i
		}
	}
	return -1
}

func paramNumber(sig, field string, raw json.RawMessage, integer bool) (*big.Rat, error) {
	path := "signal_params." + sig + "." + field
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil || len(o) != 1 {
		return nil, badField(path, "Only "+field+" is allowed.")
	}
	tok, ok := o[field]
	n := json.Number(bytes.TrimSpace(tok)) // the raw token: a quoted string never matches the number grammar
	r, exact := exactNumber(n)
	if !ok || !exact || r.Sign() <= 0 || r.Cmp(big.NewRat(1000000000, 1)) > 0 || integer && (!r.IsInt() || r.Cmp(big.NewRat(1000, 1)) > 0) {
		return nil, badField(path, "A positive number. "+numMsg)
	}
	return r, nil
}

func ratText(r *big.Rat) string {
	s := r.FloatString(MaxHealthDecimals)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func canonWeights(w [numSignals]*big.Rat) []byte {
	var b bytes.Buffer
	b.WriteString(`{"schema_version":1`)
	for i, n := range SignalNames {
		b.WriteString(`,"` + n + `":` + numText(w[i]))
	}
	b.WriteString("}")
	return b.Bytes()
}

// numText is a JSON number with at least one digit and no exponent.
func numText(r *big.Rat) string {
	s := ratText(r)
	if s == "" {
		return "0"
	}
	return s
}

func canonParams(p HealthParams) []byte {
	return []byte(`{"v":1,"open_escalations":{"bad_at":` + numText(p.BadAt[SigEscalations]) + `},"sla_breaches":{"bad_at":` + numText(p.BadAt[SigBreaches]) +
		`},"csat":{"min_responses":` + strconv.Itoa(p.MinResponses) + `},"ticket_volume_trend":{"bad_at":` + numText(p.BadAt[SigTrend]) + `}}`)
}

// validCron accepts the classic five fields (minute hour day-of-month month day-of-week) of numbers, ranges, lists, steps and *; no names or macros.
func validCron(s string) bool {
	f := strings.Fields(s)
	if len(f) != 5 || len(s) > 255 {
		return false
	}
	lim := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for i, field := range f {
		for _, part := range strings.Split(field, ",") {
			if !cronPart(part, lim[i][0], lim[i][1]) {
				return false
			}
		}
	}
	return true
}

func cronPart(p string, lo, hi int) bool {
	rng, step, hasStep := strings.Cut(p, "/")
	if hasStep {
		if n, err := strconv.Atoi(step); err != nil || n < 1 || n > hi || step != strconv.Itoa(n) {
			return false
		}
	}
	if rng == "*" {
		return true
	}
	a, b, isRange := strings.Cut(rng, "-")
	x, ok := cronNum(a, lo, hi)
	if !ok {
		return false
	}
	if !isRange {
		return true
	}
	y, ok := cronNum(b, lo, hi)
	return ok && x <= y
}

func cronNum(s string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && s == strconv.Itoa(n) && n >= lo && n <= hi
}
