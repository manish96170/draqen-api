package segment

import (
	"strings"
	"testing"
	"time"
)

const cutoff = 90 * time.Second

func urlOfLen(n int) string {
	p := "https://a.example/"
	return p + strings.Repeat("x", n-len(p))
}

func TestURLCapBoundary(t *testing.T) {
	b, err := ExtractText("see "+urlOfLen(MaxURLBytes)+" now", Options{})
	if err != nil || b.Source != "see \u27e6p0\u27e7 now" {
		t.Fatalf("a URL of exactly the cap must be protected whole: %q %v", b.Source, err)
	}
	if _, err := ExtractText(urlOfLen(MaxURLBytes+1), Options{}); code(err) != CodeURLTooLong {
		t.Fatalf("one byte over the cap: %v", err)
	}
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + urlOfLen(MaxURLBytes+1) + `"}]}]}`
	if _, err := Extract([]byte(doc), Options{}); code(err) != CodeURLTooLong {
		t.Fatalf("Extract: %v", err)
	}
}

// Hostile inputs must finish: a quadratic trim took 95 s for 1.9 MB of closing brackets. Inputs over the scan limit
// are refused outright; the ones just under it must pass through the whole pipeline. Linearity itself is asserted on
// operation counts (TestTrimTailWorkIsLinear); the wall clock here is only a cut-off of at least 20x the observed
// time (0.15 s per case, 3.5 s with -race), there to turn a hang into a failure.
func TestHostileTextIsLinear(t *testing.T) {
	big := MaxScanBytes - 1000
	cases := map[string]string{
		"brackets": "http://a" + strings.Repeat(")", 8000),
		"dots":     "http://a" + strings.Repeat(".", 8000),
		"mixed":    "http://a" + strings.Repeat(".)]", 2600),
		"at-signs": strings.Repeat("a@", big/2),
		"handles":  strings.Repeat("@a", big/2),
		"hash":     strings.Repeat("#a-", big/3),
		"colons":   strings.Repeat(":ab", big/3),
		"keys":     strings.Repeat("DQ-1 ", big/5),
		"marks":    "a" + strings.Repeat("\u0301", big/2),
		"letters":  strings.Repeat("a", big),
		"words":    strings.Repeat("word ", big/5),
	}
	for name, s := range cases {
		start := time.Now()
		_, _ = ExtractText(s, Options{TeamKeys: map[string]struct{}{"DQ": {}}})
		if d := time.Since(start); d > cutoff {
			t.Errorf("%s: %v", name, d)
		}
	}
}

func TestOversizedTextIsRefusedFast(t *testing.T) {
	for _, tail := range []string{")", "]", ".", "@a", "a/"} {
		s := "http://a" + strings.Repeat(tail, 1900000/len(tail))
		start := time.Now()
		if _, err := ExtractText(s, Options{}); code(err) != CodeTooLarge {
			t.Errorf("%q: %v", tail, err)
		}
		if d := time.Since(start); d > cutoff {
			t.Errorf("%q: refusal took %v", tail, d)
		}
	}
	// the trim itself, called directly on the input that took 95 s
	in := "http://a" + strings.Repeat(")", 1900000)
	got, work := trimTailWork(in, urlTail)
	if got != "http://a" || work > 8*len(in) {
		t.Errorf("trim = %d bytes after %d steps", len(got), work)
	}
}

func TestTrimTailBalance(t *testing.T) {
	for in, want := range map[string]string{
		"a)":       "a",
		"a_(b))":   "a_(b)",
		"a_(b).":   "a_(b)",
		"a]]":      "a",
		"a[b]]":    "a[b]",
		"a.,;)":    "a",
		"(a":       "(a",
		"...":      "",
		"a日。":      "a日。",
		"a\u2026)": "a",
	} {
		if got := trimTail(in, urlTail); got != want {
			t.Errorf("trimTail(%q) = %q, want %q", in, got, want)
		}
	}
}
