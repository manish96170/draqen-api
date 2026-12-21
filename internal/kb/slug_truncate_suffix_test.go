package kb_test

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestSlugSuffixAfterTruncationNeverSplitsACharacter(t *testing.T) {
	bases := []string{
		strings.Repeat("क्षि", 40), strings.Repeat("ก็", 40), strings.Repeat("字", 80), strings.Repeat("слово-", 20),
		kb.Slugify(strings.Repeat("हिन्दी भाषा ", 20)),
	}
	for _, max := range []int{60, 80} {
		for _, b := range bases {
			base := kb.TruncateSlug(b, max)
			for _, n := range []int{2, 9, 10, 99, 1000} {
				got, ok := kb.WithSuffixCap(base, n, max)
				suf := "-" + strconv.Itoa(n)
				if !ok || !strings.HasSuffix(got, suf) || utf8.RuneCountInString(got) > max || !kb.ValidSlug(got) {
					t.Fatalf("max %d n %d: %q ok=%v", max, n, got, ok)
				}
				stem := strings.TrimSuffix(got, suf)
				if stem == "" || strings.HasSuffix(stem, "-") || !wholeWordEnd(stem, base) && !endsClean(stem) {
					t.Fatalf("stem %q before the suffix ends in a mark or hyphen", stem)
				}
				if p, ok := kb.WithPathSuffixCap("parent/"+base, n, max); !ok || p != "parent/"+got {
					t.Fatalf("path suffix %q != %q", p, got)
				}
			}
		}
	}
}

func TestSlugifyNeverEmptyAfterTruncation(t *testing.T) {
	for _, in := range []string{"\u0301\u0301", "---", "!!!", "e\u0301" + strings.Repeat("\u0301", 100), "क्" + strings.Repeat("ष", 10)} {
		for _, max := range []int{1, 2, 5} {
			got := kb.SlugifyCap(in, max)
			if got == "" || (got != kb.DefaultSlug && !endsClean(got)) {
				t.Errorf("%q max %d: %q", in, max, got)
			}
		}
	}
}

func TestSlugTruncationNeverSplitsAConjunct(t *testing.T) {
	word := strings.Repeat("क्षि", 40)
	for _, max := range []int{80, 60, 79, 78, 59, 58, 7, 5, 4} {
		got := kb.TruncateSlug(word, max)
		if n := utf8.RuneCountInString(got); n == 0 || n > max || (max >= 4 && n%4 != 0) {
			t.Errorf("max %d: %d code points %q splits a conjunct", max, n, got)
		}
		if strings.HasSuffix(got, "\u094d") {
			t.Errorf("max %d ends in a virama", max)
		}
		for _, n := range []int{2, 10} {
			if s, ok := kb.WithSuffixCap(got, n, max); ok {
				stem := strings.TrimSuffix(s, "-"+strconv.Itoa(n))
				if c := utf8.RuneCountInString(stem); c == 0 || (max >= 8 && c%4 != 0) || utf8.RuneCountInString(s) > max {
					t.Errorf("max %d n %d: %q", max, n, s)
				}
			}
		}
	}
	if got := kb.TruncateSlug(word, 80); utf8.RuneCountInString(got) != 80 {
		t.Errorf("an exact cluster boundary keeps all 80: %d", utf8.RuneCountInString(got))
	}
	if got := kb.TruncateSlug("क्षि", 3); got != "क्ष" {
		t.Errorf("a first cluster longer than the cap falls back to a prefix: %q", got)
	}
	if got := kb.TruncateSlug("कष\u200dब"+strings.Repeat("क", 5), 3); strings.HasSuffix(got, "\u200d") {
		t.Errorf("ZWJ at the end: %q", got)
	}
}

func TestWithSuffixCapNeverExceedsTheCap(t *testing.T) {
	if got, ok := kb.WithSuffixCap("a", 2, 2); ok || got != "" {
		t.Errorf("a suffix that leaves no stem is refused with (\"\", false): %q %v", got, ok)
	}
	if got, ok := kb.WithSuffixCap("abc", 2, 3); !ok || got != "a-2" {
		t.Errorf("got %q %v", got, ok)
	}
	if got, ok := kb.WithSuffixCap("abc", 100, 3); ok || got != "" {
		t.Errorf("got %q %v", got, ok)
	}
	for _, base := range []string{"a", "abc", "字字字字", "क्षि"} {
		for max := 1; max <= 8; max++ {
			for _, n := range []int{2, 9, 10} {
				if got, ok := kb.WithSuffixCap(base, n, max); ok && (utf8.RuneCountInString(got) > max || !kb.ValidSlug(got)) {
					t.Errorf("%q n %d max %d: %q", base, n, max, got)
				}
			}
		}
	}
	if _, ok := kb.NextFreePathCap("p/a", func(string) bool { return true }, 5, 2); ok {
		t.Error("NextFreePathCap must report false, not an over-cap path")
	}
}

func TestSlugifyFallbackHonoursTheCap(t *testing.T) {
	for _, in := range []string{"", "---", "!!!"} {
		for max, want := range map[int]string{80: "untitled", 8: "untitled", 3: "unt", 1: "u"} {
			if got := kb.SlugifyCap(in, max); got != want {
				t.Errorf("%q max %d: %q want %q", in, max, got, want)
			}
		}
	}
}
