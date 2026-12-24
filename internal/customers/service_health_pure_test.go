package customers

import (
	"math/big"
	"slices"
	"testing"
)

func rat(t *testing.T, s string) *big.Rat {
	t.Helper()
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("bad rat %q", s)
	}
	return r
}

func cfgWith(t *testing.T, w [4]string, bad [4]string, minResp int) HealthConfig {
	c := DefaultHealthConfig()
	for i := range w {
		c.Weights[i] = rat(t, w[i])
		if bad[i] != "" {
			c.Params.BadAt[i] = rat(t, bad[i])
		}
	}
	c.Params.MinResponses = minResp
	return c
}

// Goldens are derived from RULE-31 and F14 8.3 (defaults: weights .30/.30/.25/.15, bad_at 5/10/-/1, min_responses 3). The expected values are computed by hand in each comment.
func TestHealthGoldens(t *testing.T) {
	d := DefaultHealthConfig()
	zero := &big.Rat{}
	cases := []struct {
		name    string
		cfg     HealthConfig
		in      HealthInputs
		want    int
		missing []string
	}{
		// esc 2 -> 1-2/5 = .6; sla 3 -> 1-3/10 = .7; csat 4.0 -> (4-1)/4 = .75; trend (6-4)/4 = .5 -> 1-.5 = .5
		// sum = .3*.6 + .3*.7 + .25*.75 + .15*.5 = .18 + .21 + .1875 + .075 = .6525 -> 65.25 -> 65
		{"all four", d, HealthInputs{Escalations: 2, Breaches: 3, CSATAvg: rat(t, "4"), CSATCount: 10, Recent: 6, Prior: 4}, 65, nil},
		// csat has 2 responses (< 3): dropped; esc 0 -> 1, sla 0 -> 1, trend (0-0)/max(0,1) = 0 -> 1; weights .3+.3+.15 = .75; 100 * .75/.75 = 100
		{"csat missing", d, HealthInputs{CSATAvg: rat(t, "5"), CSATCount: 2}, 100, []string{"csat"}},
		// esc 5 -> 0; sla 10 -> 0; csat 5.0 -> 1; trend (3-1)/1 = 2 -> clamp 1 -> 0; 100 * (.25*1) / 1 = 25
		{"worst but csat", d, HealthInputs{Escalations: 5, Breaches: 10, CSATAvg: rat(t, "5"), CSATCount: 3, Recent: 3, Prior: 1}, 25, nil},
		// beyond bad_at clamps at 0: esc 50 -> 0, sla 100 -> 0, csat 1.0 -> 0, trend 10 -> 0: score 0
		{"all clamped", d, HealthInputs{Escalations: 50, Breaches: 100, CSATAvg: rat(t, "1"), CSATCount: 5, Recent: 11, Prior: 1}, 0, nil},
		// a falling trend: (1-5)/5 = -.8 -> clamp 0 -> score 1; esc 0 -> 1; sla 0 -> 1; no csat: 100
		{"falling trend", d, HealthInputs{Recent: 1, Prior: 5}, 100, []string{"csat"}},
		// tie, half-up: weights 1,0,0,0, esc 99 with bad_at 200 -> 1-.495 = .505 -> 50.5 -> 51
		{"tie up", cfgWith(t, [4]string{"1", "0", "0", "0"}, [4]string{"200", "10", "", "1"}, 3), HealthInputs{Escalations: 99}, 51, []string{"csat"}},
		// esc 101 with bad_at 200 -> 1-.505 = .495 -> 49.5 -> 50
		{"tie 49.5", cfgWith(t, [4]string{"1", "0", "0", "0"}, [4]string{"200", "10", "", "1"}, 3), HealthInputs{Escalations: 101}, 50, []string{"csat"}},
	}
	_ = zero
	for _, c := range cases {
		r := Evaluate(c.cfg, c.in)
		if r.Score == nil || *r.Score != c.want {
			t.Errorf("%s: score %v, want %d", c.name, r.Score, c.want)
		}
		if !slices.Equal(r.Missing, c.missing) {
			t.Errorf("%s: missing %v, want %v", c.name, r.Missing, c.missing)
		}
	}
}

func TestHealthNullScoreCases(t *testing.T) {
	// only csat has weight and it is missing: zero total weight over the computable signals
	c := cfgWith(t, [4]string{"0", "0", "1", "0"}, [4]string{"5", "10", "", "1"}, 3)
	if r := Evaluate(c, HealthInputs{CSATCount: 1}); r.Score != nil {
		t.Errorf("zero total weight: %d", *r.Score)
	}
	// fewer than two computable signals is null, whatever the weights
	var r HealthResult
	r.Signals[0] = SignalResult{Present: true, Value: &big.Rat{}, Score: big.NewRat(1, 1)}
	if combine(DefaultHealthConfig().Weights, &r); r.Score != nil {
		t.Errorf("one signal: %d", *r.Score)
	}
}

func TestHealthPropertiesMonotoneAndRenormalised(t *testing.T) {
	d := DefaultHealthConfig()
	prev := 101
	for esc := int64(0); esc <= 8; esc++ { // more open escalations never raise the score
		s := *Evaluate(d, HealthInputs{Escalations: esc, CSATAvg: rat(t, "3"), CSATCount: 5}).Score
		if s > prev {
			t.Fatalf("esc %d raised the score to %d from %d", esc, s, prev)
		}
		prev = s
	}
	prev = -1
	for _, avg := range []string{"1", "2", "3", "4", "5"} { // a better CSAT never lowers it
		s := *Evaluate(d, HealthInputs{Escalations: 1, CSATAvg: rat(t, avg), CSATCount: 4}).Score
		if s < prev {
			t.Fatalf("csat %s lowered the score", avg)
		}
		prev = s
	}
	r := Evaluate(d, HealthInputs{Escalations: 1})
	sum := &big.Rat{}
	for _, s := range r.Signals {
		if s.Present {
			sum.Add(sum, s.Weight)
		}
	}
	if sum.Cmp(big.NewRat(1, 1)) != 0 {
		t.Errorf("effective weights sum to %s", sum)
	}
	if r.Signals[2].Present {
		t.Error("csat present without responses")
	}
}

func TestHealthBandHysteresisTable(t *testing.T) {
	b := HealthBands{HealthyMin: 70, WatchMin: 40}
	for _, c := range []struct {
		prev  string
		score int
		want  string
	}{
		{"", 100, "good"}, {"", 70, "good"}, {"", 69, "watch"}, {"", 40, "watch"}, {"", 39, "at_risk"}, {"", 0, "at_risk"},
		{"good", 70, "good"}, {"good", 69, "good"}, {"good", 68, "watch"}, {"good", 40, "watch"}, {"good", 39, "watch"}, {"good", 38, "at_risk"}, {"good", 10, "at_risk"},
		{"watch", 100, "good"}, {"watch", 72, "good"}, {"watch", 71, "watch"}, {"watch", 70, "watch"}, {"watch", 40, "watch"}, {"watch", 39, "watch"}, {"watch", 38, "at_risk"},
		{"at_risk", 0, "at_risk"}, {"at_risk", 41, "at_risk"}, {"at_risk", 42, "watch"}, {"at_risk", 71, "watch"}, {"at_risk", 72, "good"}, {"at_risk", 100, "good"},
	} {
		if got := HealthBand(c.score, c.prev, b); got != c.want {
			t.Errorf("prev %q score %d: %s, want %s", c.prev, c.score, got, c.want)
		}
	}
}
