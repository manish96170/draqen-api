package glossary

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func TestNormalizeWithMapGoldens(t *testing.T) {
	cases := []struct {
		name string
		in   string
		norm string
		to   []int
	}{
		{"sharp s stays", "Stra\u00dfe", "stra\u00dfe", []int{0, 1, 2, 3, 4, 5}},
		{"capital sharp s", "\u1e9e", "\u00df", []int{0}},
		{"fi ligature expands", "a\ufb01b", "afib", []int{0, 1, 1, 2}},
		{"turkish dotted capital I", "\u0130stanbul", "istanbul", []int{0, 1, 2, 3, 4, 5, 6, 7}},
		{"final sigma joins sigma", "\u03c2\u03a3", "\u03c3\u03c3", []int{0, 1}},
		{"kelvin sign", "\u212a", "k", []int{0}},
		{"titlecase dz expands", "\u01c5", "d\u017e", []int{0, 0}},
		{"whitespace run collapses", "A \t\u00a0\nB", "a b", []int{0, 1, 5}},
		{"leading and trailing runs kept as one", "  x  ", " x ", []int{0, 2, 3}},
		{"invalid byte becomes replacement rune", "\xff", "\ufffd", []int{0}},
		{"empty", "", "", []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			norm, to := normalizeWithMap(c.in)
			if string(norm) != c.norm {
				t.Fatalf("norm = %q, want %q", string(norm), c.norm)
			}
			if !slices.Equal(to, c.to) {
				t.Fatalf("toOrig = %v, want %v", to, c.to)
			}
		})
	}
}

func TestNormalizeString(t *testing.T) {
	if got := Normalize("  The \u00a0\ufb01SH  "); got != " the fish " {
		t.Fatalf("Normalize = %q", got)
	}
}

func checkInvariants(t *testing.T, s string) {
	t.Helper()
	norm, to := normalizeWithMap(s)
	if len(norm) != len(to) {
		t.Fatalf("len(norm)=%d len(toOrig)=%d for %q", len(norm), len(to), s)
	}
	n := utf8.RuneCountInString(s)
	prev := 0
	for i, o := range to {
		if o < 0 || o >= n || o < prev {
			t.Fatalf("toOrig[%d]=%d out of range or decreasing (n=%d, prev=%d) for %q", i, o, n, prev, s)
		}
		prev = o
	}
	for i := 1; i < len(norm); i++ {
		if norm[i] == ' ' && norm[i-1] == ' ' {
			t.Fatalf("whitespace run not collapsed in %q", string(norm))
		}
	}
	if again := Normalize(string(norm)); again != string(norm) {
		t.Fatalf("not idempotent: %q -> %q", string(norm), again)
	}
}

func TestNormalizeInvariantsCorpus(t *testing.T) {
	for _, s := range seedCorpus() {
		checkInvariants(t, s)
	}
}

func seedCorpus() []string {
	return []string{
		"", " ", "a", "Stra\u00dfe", "\ufb01\ufb02\ufb03", "\u0130\u0131I\u0307", "\u212a\u2126\u00c5",
		"  a \t b\n\n c  ", "\u3000\u00a0\u2003x", "\ufdfa", "\u2460\u2474\u2488", "\xff\xfe", "\xed\xa0\x80",
		"\u0041\u030a", "\u1e9e\u03a3\u03c2", "\u01c4\u01c5\u01c6", "\U0001d400\U0001f600", "\u0345\u0345",
	}
}

func FuzzNormalizeWithMap(f *testing.F) {
	for _, s := range seedCorpus() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { checkInvariants(t, s) })
}
