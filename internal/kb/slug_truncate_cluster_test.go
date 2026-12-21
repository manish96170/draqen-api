package kb_test

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestArabicSuffixAfterTruncation(t *testing.T) {
	title := "كَيْفِيَّةُ إِعَادَةِ تَعْيِينِ كَلِمَةِ الْمُرُورِ الْخَاصَّةِ بِحِسَابِكَ فِي الْمِنَصَّةِ الْجَدِيدَةِ خُطْوَةً بِخُطْوَةٍ"
	for _, max := range []int{80, 60} {
		base := kb.SlugifyCap(title, max)
		for _, n := range []int{2, 3, 10} {
			got, ok := kb.WithSuffixCap(base, n, max)
			suf := "-" + strconv.Itoa(n)
			if !ok || !strings.HasSuffix(got, suf) || utf8.RuneCountInString(got) > max || !kb.ValidSlug(got) {
				t.Fatalf("max %d n %d: %q ok=%v", max, n, got, ok)
			}
			stem := strings.TrimSuffix(got, suf)
			if stem == "" || strings.HasSuffix(stem, "-") || !wholeWordEnd(stem, kb.SlugifyCap(title, 1000)) && !endsClean(stem) {
				t.Fatalf("stem %q", stem)
			}
		}
	}
}

func TestSlugTruncationKeepsAConjunctWithAMarkAfterTheVirama(t *testing.T) {
	word := "अ" + strings.Repeat("क्\u0951ष", 15)
	for max := 3; max <= 40; max++ {
		got := kb.TruncateSlug(word, max)
		r := []rune(got)
		if len(r) == 0 || len(r) > max {
			t.Fatalf("max %d: %q", max, got)
		}
		if len(r) > 1 && len(r) < utf8.RuneCountInString(word) && r[len(r)-1] != 'ष' {
			t.Fatalf("max %d: %q splits a conjunct (ends in %q)", max, got, r[len(r)-1])
		}
	}
}

func TestSlugTruncationNeverCutsInsideAHangulSequence(t *testing.T) {
	for name, tail := range map[string]string{
		"L+LV":   "\u1100\uac00",
		"L+V":    "\u1100\u1161",
		"L+L+LV": "\u1100\u1100\uac00",
		"LV+T":   "\uac00\u11a8",
		"V+T":    "\u1161\u11a8",
		"LVT+T":  "\uac01\u11a8",
		"T+T":    "\u11a8\u11a8",
		"V+V":    "\u1161\u1161",
	} {
		n := utf8.RuneCountInString(tail)
		for pad := 60 - n + 1; pad <= 60; pad++ {
			word := strings.Repeat("x", pad) + tail + "x"
			got := kb.TruncateSlug(word, 60)
			if utf8.RuneCountInString(got) > 60 || strings.HasSuffix(got, tail[:len(tail)-3]) && !strings.HasSuffix(got, tail) {
				t.Errorf("%s pad %d: cut inside the sequence: %q", name, pad, got[pad:])
			}
		}
	}
	if got := kb.TruncateSlug(strings.Repeat("x", 57)+"\u1100\uac00x", 60); got != strings.Repeat("x", 57)+"\u1100\uac00x" {
		t.Errorf("a fitting slug is untouched")
	}
	if got := kb.TruncateSlug(strings.Repeat("x", 59)+"\u1100\uac00x", 60); got != strings.Repeat("x", 59) {
		t.Errorf("got %q", got[59:])
	}
}
