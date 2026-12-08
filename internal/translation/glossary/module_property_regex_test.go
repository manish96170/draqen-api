package glossary

import (
	"math/rand"
	"regexp"
	"testing"
)

var densePatterns = []string{`a+`, `ab?`, `[ab]c`, `a`, `b+c?`, `c|ab`, `\bab`}

// TestPropertyDenseRegexAndLiterals mixes regex entries (often identical
// spans) with literal entries on dense text and checks the same invariants as
// the literal property test, with the regex candidates taken from regexp.
func TestPropertyDenseRegexAndLiterals(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	for iter := 0; iter < 2000; iter++ {
		es, text := randEntries(r), randStr(r, r.Intn(40))
		var spans [][2]int
		spans = append(spans, occurrences(es, text)...)
		for i := 0; i < 1+r.Intn(4); i++ {
			p := densePatterns[r.Intn(len(densePatterns))]
			e := ent(100+i, p, ModeRegex)
			e.Scope, e.Priority = Scope(r.Intn(3)), r.Intn(3)
			es = append(es, e)
			re := regexp.MustCompile(p)
			re.Longest()
			for _, sp := range re.FindAllStringIndex(text, -1) {
				if sp[0] < sp[1] {
					spans = append(spans, [2]int{sp[0], sp[1]})
				}
			}
		}
		ms := run(t, mustBuild(t, es...), text, Options{})
		for i, m := range ms {
			if m.Start >= m.End || i > 0 && ms[i-1].End > m.Start {
				t.Fatalf("overlap or order: %+v in %q", ms, text)
			}
		}
		for _, c := range spans {
			if !dominated(ms, c) {
				t.Fatalf("candidate %v of %q not covered: %+v", c, text, ms)
			}
		}
		r.Shuffle(len(es), func(i, j int) { es[i], es[j] = es[j], es[i] })
		if !sameMatches(ms, run(t, mustBuild(t, es...), text, Options{})) {
			t.Fatalf("entry order changed the result for %q", text)
		}
	}
}
