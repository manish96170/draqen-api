package oracle

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math/bits"
	"net/http"
	"slices"
	"strings"
	"time"
)

// CompareResponses asserts that a hidden resource answers exactly like a nonexistent one: same status, byte-identical body (and so the same
// size class), and the same headers except the volatile ones.
func CompareResponses(name string, hidden, absent Response, volatile []string) []Finding {
	var out []Finding
	add := func(k Kind, d string) { out = append(out, Finding{Endpoint: name, Kind: k, Detail: d}) }
	if hidden.Status != absent.Status {
		add(KindStatus, fmt.Sprintf("hidden %d, absent %d", hidden.Status, absent.Status))
	}
	if !bytes.Equal(hidden.Body, absent.Body) {
		add(KindBody, fmt.Sprintf("hidden %d bytes, absent %d bytes, first difference at offset %d", len(hidden.Body), len(absent.Body), firstDiff(hidden.Body, absent.Body)))
		if sizeClass(len(hidden.Body)) != sizeClass(len(absent.Body)) {
			add(KindSize, fmt.Sprintf("hidden class %d, absent class %d", sizeClass(len(hidden.Body)), sizeClass(len(absent.Body))))
		}
	}
	for _, k := range headerKeys(hidden.Header, absent.Header, volatile) {
		h, a := hidden.Header.Values(k), absent.Header.Values(k)
		slices.Sort(h)
		slices.Sort(a)
		if !slices.Equal(h, a) {
			add(KindHeader, fmt.Sprintf("%s: hidden %d values, absent %d values", k, len(h), len(a)))
		}
	}
	return out
}

func headerKeys(a, b http.Header, volatile []string) []string {
	skip := map[string]bool{}
	for _, v := range volatile {
		skip[http.CanonicalHeaderKey(v)] = true
	}
	set := map[string]bool{}
	for _, h := range []http.Header{a, b} {
		for k := range h {
			if c := http.CanonicalHeaderKey(k); !skip[c] {
				set[c] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

func sizeClass(n int) int { return bits.Len(uint(n)) }

// CompareObservations asserts a hidden fixture changed no count, group count, sort order, cursor or moved_to.
func CompareObservations(name string, before, after Observation) []Finding {
	var out []Finding
	add := func(k Kind, d string) { out = append(out, Finding{Endpoint: name, Kind: k, Detail: d}) }
	if !maps.Equal(before.Counts, after.Counts) {
		add(KindCount, "a count changed after the hidden fixture")
	}
	if !maps.EqualFunc(before.Groups, after.Groups, maps.Equal) {
		add(KindGroup, "a group count changed after the hidden fixture")
	}
	if !slices.Equal(before.Order, after.Order) {
		add(KindOrder, "sort order changed: "+strings.Join(before.Order, ",")+" -> "+strings.Join(after.Order, ","))
	}
	if !slices.Equal(before.Cursors, after.Cursors) {
		add(KindCursor, "a cursor changed after the hidden fixture")
	}
	if !maps.Equal(before.MovedTo, after.MovedTo) {
		add(KindMoved, "moved_to changed after the hidden fixture")
	}
	return out
}

var alwaysVolatile = []string{"Date", "X-Request-Id"}

// runOne returns the findings and whether the comparison really ran (a transport error or a fixture failure is a finding and not a compare).
func runOne(ctx context.Context, e Endpoint, o Options) ([]Finding, bool) {
	fail := func(k Kind, err error) ([]Finding, bool) {
		return []Finding{{Endpoint: e.Name, Kind: k, Detail: err.Error()}}, false
	}
	f := e.Fixture
	before, err := f.Observe(ctx)
	if err != nil {
		return fail(KindFixture, fmt.Errorf("observe before: %w", err))
	}
	if err := f.Hide(ctx); err != nil {
		return fail(KindFixture, fmt.Errorf("hide: %w", err))
	}
	after, err := f.Observe(ctx)
	if err != nil {
		return fail(KindFixture, fmt.Errorf("observe after: %w", err))
	}
	if before.empty() || after.empty() {
		return fail(KindFixture, fmt.Errorf("observation is empty (nothing to compare)"))
	}
	out := CompareObservations(e.Name, before, after)
	vol := append(slices.Clone(e.Volatile), alwaysVolatile...)
	var ht, at []time.Duration
	for range o.Samples {
		h, hd, err := timed(ctx, e.Do, f.Hidden, o.Now)
		if err != nil {
			return append(out, Finding{Endpoint: e.Name, Kind: KindError, Detail: "hidden: " + err.Error()}), false
		}
		a, ad, err := timed(ctx, e.Do, f.Absent, o.Now)
		if err != nil {
			return append(out, Finding{Endpoint: e.Name, Kind: KindError, Detail: "absent: " + err.Error()}), false
		}
		out = append(out, CompareResponses(e.Name, h, a, vol)...)
		ht, at = append(ht, hd), append(at, ad)
	}
	return append(out, CompareTiming(e.Name, median(ht), median(at), o.StrictTiming)...), true
}
