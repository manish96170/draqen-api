package segment

import (
	"strings"
	"testing"
)

// The old trim recounted the brackets for every character it gave back: quadratic. The counted work of the new one
// is a function of the length only, so doubling the input at most doubles it (no clock involved).
func TestTrimTailWorkIsLinear(t *testing.T) {
	tails := map[string]string{
		"brackets": ")", "dots": ".", "mixed": ".)]", "square": "]", "multibyte": "\u2026)",
		"balanced": "(a)", "heads": "(", "none": "a",
	}
	for name, unit := range tails {
		var prev, prevLen int
		for _, reps := range []int{1000, 2000, 4000, 8000, 16000} {
			s := "http://a" + strings.Repeat(unit, reps)
			_, work := trimTailWork(s, urlTail)
			if work > 8*len(s) {
				t.Errorf("%s x%d: %d steps for %d bytes", name, reps, work, len(s))
			}
			if prev > 0 && float64(work) > 2.05*float64(prev)*float64(len(s))/float64(prevLen) {
				t.Errorf("%s x%d: work %d -> %d is more than proportional to %d -> %d bytes", name, reps, prev, work, prevLen, len(s))
			}
			prev, prevLen = work, len(s)
		}
	}
}

func TestTrimTailWorkMatchesTrimTail(t *testing.T) {
	for _, in := range []string{"a)", "a_(b)).", "a[b]]", "...", "", "a\u2026)"} {
		got, work := trimTailWork(in, urlTail)
		if got != trimTail(in, urlTail) || work < 0 {
			t.Errorf("%q: %q", in, got)
		}
	}
}
