package glossary

import (
	"strings"
	"testing"
	"unicode"
)

func TestSimpleFoldEquivalence(t *testing.T) {
	for _, p := range [][2]string{{"\u039f\u03a3", "\u03bf\u03c2"}, {"\u00df", "\u1e9e"}, {"K", "\u212a"}, {"\u03b8", "\u03d1"}, {"i", "I"}} {
		if Normalize(p[0]) != Normalize(p[1]) {
			t.Errorf("%q and %q normalise differently: %q %q", p[0], p[1], Normalize(p[0]), Normalize(p[1]))
		}
	}
	if Normalize("\u0130") != "i" || Normalize("\u0131") != "\u0131" {
		t.Errorf("turkish: %q %q", Normalize("\u0130"), Normalize("\u0131"))
	}
}

func TestEqualFoldImpliesSameNormalForm(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r < 0xE000 {
			continue
		}
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if strings.EqualFold(string(r), string(f)) && Normalize(string(r)) != Normalize(string(f)) {
				t.Fatalf("U+%04X and U+%04X are simple-fold equal but normalise to %q and %q", r, f, Normalize(string(r)), Normalize(string(f)))
			}
		}
	}
}
