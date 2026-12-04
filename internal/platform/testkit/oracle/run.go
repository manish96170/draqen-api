package oracle

import (
	"bytes"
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
	controls := func(stage string, hiddenWant bool) bool {
		for _, c := range []struct {
			who, id string
			want    bool
		}{{"hidden", f.HiddenID, hiddenWant}, {"absent", f.AbsentID, false}} {
			got, err := f.Exists(ctx, c.id)
			if !step(stage+": "+c.who+" check", err) {
				return false
			}
			if got != c.want {
				bad(KindFixture, "%s: %s resource exists=%t, want %t", stage, c.who, got, c.want)
				return false
			}
		}
		return true
	}
	defer func() {
		if !step("reset after run", f.Reset(ctx)) {
			ran = false
		}
	}()
	if !step("reset before run", f.Reset(ctx)) || !controls("before Hide", false) {
		return out, false
	}
	before, err := f.Observe(ctx)
	if !step("observe before", err) {
		return out, false
	}
	before = snapshot(before)
	if !step("hide", f.Hide(ctx, f.HiddenID)) || !controls("after Hide", true) {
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
	fs, ok := compareRequests(ctx, e, o, func() bool { return controls("during comparison", true) })
	return append(out, fs...), ok
}

// compareRequests sends the hidden and absent requests o.Samples times and compares each pair and the timing classes. check runs before the first pair and after every pair, so a resource that vanishes or a request that changes state cannot go unnoticed.
func compareRequests(ctx context.Context, e Endpoint, o Options, check func() bool) (out []Finding, ok bool) {
	bad := func(format string, err error) {
		out = append(out, Finding{Endpoint: e.Name, Kind: KindError, Detail: fmt.Sprintf(format, err)})
	}
	hr, ar := e.Fixture.requests()
	var ht, at []time.Duration
	if !check() {
		return out, false
	}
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
		if !check() {
			return out, false
		}
	}
	return append(out, CompareTiming(e.Name, median(ht), median(at), o.StrictTiming)...), true
}

// copyResponse is a variable only so a test can make the copy slow.
var copyResponse = own

// own copies a response so a Doer that reuses its buffers or header map cannot change an answer already taken.
func own(r Response) Response {
	return Response{Status: r.Status, Header: r.Header.Clone(), Body: bytes.Clone(r.Body)}
}
