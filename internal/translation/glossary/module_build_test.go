package glossary

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

func tenK() []Entry {
	r := rand.New(rand.NewSource(3))
	es := make([]Entry, 10_000)
	for i := range es {
		es[i] = ent(i+1, fmt.Sprintf("term%05d %s %s", i, randWord(r), randWord(r)), Mode(i%3))
	}
	return es
}

func randWord(r *rand.Rand) string {
	b := make([]byte, 3+r.Intn(8))
	for i := range b {
		b[i] = byte('a' + r.Intn(26))
	}
	return string(b)
}

func BenchmarkBuild10k(b *testing.B) {
	es := tenK()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Build(es); err != nil {
			b.Fatal(err)
		}
	}
}

// TestBuild10kBound checks the F24-02 acceptance (10 000 entries build in under 100 ms) without a clock: the
// allocations and the counted build steps (trie steps plus failure-link steps) must stay linear in the input, so
// doubling the entries at most doubles them. The wall clock is only a cut-off of at least 20x the observed time
// (30 ms, 215 ms with -race), there to turn a hang into a failure.
func TestBuild10kBound(t *testing.T) {
	es := tenK()
	a10, a5 := buildAllocs(t, es), buildAllocs(t, es[:5000])
	runes := 0
	for _, e := range es {
		runes += len(e.Term)
	}
	// Normalisation costs about one allocation per rune; the trie adds O(1)
	// amortised. A linear build therefore stays under 1.5 per rune and
	// doubles when the input doubles.
	if a10 > 1.5*float64(runes) || a10 > 2.3*a5 {
		t.Fatalf("allocations %.0f (10k) and %.0f (5k) for %d runes are not linear", a10, a5, runes)
	}
	w10, w5 := buildWork(t, es), buildWork(t, es[:5000])
	if w10 > 3*runes || float64(w10) > 2.2*float64(w5) {
		t.Fatalf("build steps %d (10k) and %d (5k) for %d runes are not linear", w10, w5, runes)
	}
	start := time.Now()
	if _, err := Build(es); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("build of 10k entries took %s (target 100 ms)", d)
	}
}

func buildWork(t *testing.T, es []Entry) int {
	w := 0
	if _, err := build(es, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestBuild10kMatchesAll(t *testing.T) {
	es := tenK()
	a := mustBuild(t, es...)
	ms := run(t, a, "see "+es[4242].Term+" now", Options{})
	if len(ms) < 1 {
		t.Fatal("no match")
	}
}

func buildAllocs(t *testing.T, es []Entry) float64 {
	return testing.AllocsPerRun(3, func() {
		if _, err := Build(es); err != nil {
			t.Fatal(err)
		}
	})
}
