package oracle

import (
	"context"
	"fmt"
	"time"
)

// runOne returns the findings and whether the comparison really ran. Callback errors are classified by step and Go type, never printed: they
// may carry response text.
func runOne(ctx context.Context, e Endpoint, o Options) (out []Finding, ran bool) {
	f := e.Fixture
	bad := func(k Kind, format string, a ...any) {
		out = append(out, Finding{Endpoint: e.Name, Kind: k, Detail: fmt.Sprintf(format, a...)})
	}
	step := func(what string, err error) bool {
		if err != nil {
			bad(KindFixture, "%s failed (%T)", what, err)
		}
		return err == nil
	}
	exists := func(what string, hidden, want bool) bool {
		fn := f.AbsentExists
		if hidden {
			fn = f.HiddenExists
		}
		got, err := fn(ctx)
		if !step(what, err) {
			return false
		}
		if got != want {
			bad(KindFixture, "%s: exists=%t, want %t", what, got, want)
		}
		return got == want
	}
	defer func() {
		if !step("reset after run", f.Reset(ctx)) {
			ran = false
		}
	}()
	if !step("reset before run", f.Reset(ctx)) || !exists("hidden before Hide", true, false) || !exists("absent before Hide", false, false) {
		return out, false
	}
	before, err := f.Observe(ctx)
	if !step("observe before", err) {
		return out, false
	}
	before = snapshot(before)
	if !step("hide", f.Hide(ctx)) || !exists("hidden after Hide", true, true) || !exists("absent after Hide", false, false) {
		return out, false
	}
	after, err := f.Observe(ctx)
	if !step("observe after", err) {
		return out, false
	}
	after = snapshot(after)
	for _, ob := range []Observation{before, after} {
		if err := f.coverage(ob); err != nil {
			bad(KindFixture, "%v", err)
			return out, false
		}
	}
	out = append(out, CompareObservations(e.Name, before, after)...)
	fs, ok := compareRequests(ctx, e, o)
	out = append(out, fs...)
	return out, ok
}

// compareRequests sends the hidden and absent requests o.Samples times and compares each pair and the timing classes.
func compareRequests(ctx context.Context, e Endpoint, o Options) (out []Finding, ok bool) {
	bad := func(format string, err error) {
		out = append(out, Finding{Endpoint: e.Name, Kind: KindError, Detail: fmt.Sprintf(format, err)})
	}
	hr, ar := e.Fixture.requests()
	var ht, at []time.Duration
	for range o.Samples {
		h, hd, err := timed(ctx, e.Do, hr, o.Now)
		if err != nil {
			bad("hidden request failed (%T)", err)
			return out, false
		}
		a, ad, err := timed(ctx, e.Do, ar, o.Now)
		if err != nil {
			bad("absent request failed (%T)", err)
			return out, false
		}
		out = append(out, CompareResponses(e.Name, h, a)...)
		ht, at = append(ht, hd), append(at, ad)
	}
	return append(out, CompareTiming(e.Name, median(ht), median(at), o.StrictTiming)...), true
}
