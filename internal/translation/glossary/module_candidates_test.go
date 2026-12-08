package glossary

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// manyA returns n regex entries that all match each "a"; with distinct the
// patterns differ textually ("a|q7"), otherwise they are identical.
func manyA(n int, distinct bool) []Entry {
	es := make([]Entry, n)
	for i := range es {
		es[i] = ent(i+1, "a", ModeRegex)
		if distinct {
			es[i].Term = fmt.Sprintf("a|q%d", i)
		}
		es[i].Scope, es[i].Priority = ScopeWorkspace, 100-i%7
	}
	es[36].Scope = ScopeCustomer
	return es
}

func TestDuplicateRegexSpansCollapse(t *testing.T) {
	for _, distinct := range []bool{false, true} {
		t.Run(fmt.Sprint("distinct=", distinct), func(t *testing.T) { collapse(t, distinct) })
	}
}

func collapse(t *testing.T, distinct bool) {
	runes := 20_000
	if raceOn {
		runes = 2_000 // the race detector inflates time and Sys; the memory bound is checked without it
	}
	a := mustBuild(t, manyA(100, distinct)...)
	text := strings.Repeat("a", runes)
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	ms := run(t, a, text, Options{})
	runtime.ReadMemStats(&after)
	if len(ms) != runes {
		t.Fatalf("%d matches, want %d", len(ms), runes)
	}
	for i, m := range ms {
		if m.Start != i || m.End != i+1 || m.Entry.ID != eid(37) {
			t.Fatalf("match %d: %+v", i, m)
		}
	}
	if d := after.Sys - before.Sys; !raceOn && d > 32<<20 {
		t.Fatalf("Match grew the process by %d MiB", d>>20)
	}
}

func TestCollectorRetainsOneCandidatePerSpan(t *testing.T) {
	col := newCollector(1000)
	a := mustBuild(t, manyA(100, true)...)
	if err := a.regexCands(strings.Repeat("a", 1000), spanPos(1000), Options{}, col); err != nil {
		t.Fatal(err)
	}
	if len(col.cs) != 1000 || col.cs[0].e.ID != eid(37) {
		t.Fatalf("%d candidates retained, first %v", len(col.cs), col.cs[0].e.ID)
	}
}

func spanPos(n int) []int {
	p := make([]int, n+1)
	for i := range p {
		p[i] = i
	}
	return p
}

func TestCandidateCapReturnsError(t *testing.T) {
	// distinct spans: every length of "a" run is a different entry, 100 terms
	// over 10 runes give far more than 8*10+64 candidates only when text is tiny
	var es []Entry
	for n := 1; n <= 40; n++ {
		es = append(es, ent(n, strings.Repeat("a", n), ModeCaseInsensitive))
	}
	a := mustBuild(t, es...)
	text := strings.Repeat("a", 40)
	if ms, err := a.Match(text, Options{}); !errors.Is(err, ErrTooManyCandidates) || ms != nil {
		t.Fatalf("40 runes, 820 spans: ms=%v err=%v", ms, err)
	}
	if _, err := mustBuild(t, es[:4]...).Match(strings.Repeat("a", 400), Options{}); err != nil {
		t.Fatalf("400 runes, 1600 spans must fit: %v", err)
	}
	if _, err := a.Match(text[:20], Options{}); err != nil {
		t.Fatalf("under cap: %v", err)
	}
}

func TestGlobalCandidateCap(t *testing.T) {
	if got := candidateLimit(1 << 30); got != MaxCandidates {
		t.Fatalf("limit %d", got)
	}
	if got := candidateLimit(10); got != 144 {
		t.Fatalf("limit %d", got)
	}
}

func TestDenseRegexAgreesWithLiteral(t *testing.T) {
	re := mustBuild(t, ent(1, `ab`, ModeRegex), ent(2, `bc`, ModeRegex))
	lit := mustBuild(t, ent(1, `ab`, ModeCaseInsensitive), ent(2, `bc`, ModeCaseInsensitive))
	text := strings.Repeat("abbc ", 50)
	if !sameMatches(run(t, re, text, Options{}), run(t, lit, text, Options{})) {
		t.Fatal("regex and literal differ on dense text")
	}
}

func TestCollectorLimitBoundary(t *testing.T) {
	col := newCollector(0)
	for i := 0; i < col.limit; i++ {
		if err := col.add(cand{bs: i, be: i + 1, rs: i, re: i + 1, e: &Entry{}}); err != nil {
			t.Fatalf("candidate %d of %d refused: %v", i, col.limit, err)
		}
	}
	if err := col.add(cand{bs: 999, be: 1000, rs: 999, re: 1000, e: &Entry{}}); !errors.Is(err, ErrTooManyCandidates) {
		t.Fatalf("over the limit: %v", err)
	}
	if err := col.add(cand{bs: 0, be: 1, rs: 0, re: 1, e: &Entry{}}); err != nil {
		t.Fatalf("a duplicate span at the limit must collapse: %v", err)
	}
}

func TestRegexStageTripsCap(t *testing.T) {
	var es []Entry
	for n := 1; n <= 10; n++ {
		es = append(es, ent(n, strings.Repeat("a", n), ModeCaseInsensitive))
	}
	for k := 11; k <= 40; k++ {
		es = append(es, ent(k, fmt.Sprintf("a{%d}", k), ModeRegex))
	}
	ms, err := mustBuild(t, es...).Match(strings.Repeat("a", 40), Options{})
	if !errors.Is(err, ErrTooManyCandidates) || ms != nil {
		t.Fatalf("355 literal + 43 regex spans over a limit of 384: ms=%v err=%v", ms, err)
	}
}

func TestIdenticalPatternsCompileOnce(t *testing.T) {
	if n := len(mustBuild(t, manyA(100, false)...).regexes); n != 1 {
		t.Fatalf("%d compiled regexes for one pattern", n)
	}
}
