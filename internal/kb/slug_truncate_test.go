package kb_test

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/kb"
	"golang.org/x/text/unicode/norm"
)

func endsClean(s string) bool {
	if s == "" || strings.HasSuffix(s, "-") {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	// a cut ends on a whole cluster: a trailing vowel sign or accent that belongs to its base is fine, a dangling virama or joiner is not
	return r != '\u200d' && r != '\u200c' && r != '\u094d'
}

// wholeWordEnd: the last word of got is a complete word of full (a word may legitimately end in a vowel sign); otherwise the cut is inside a
// word and must not end in a mark.
func wholeWordEnd(got, full string) bool {
	last := got[strings.LastIndexByte(got, '-')+1:]
	for _, w := range strings.Split(full, "-") {
		if w == last {
			return true
		}
	}
	return false
}

func checkTruncated(t *testing.T, name, got string, max int) {
	t.Helper()
	if got == "" || strings.HasSuffix(got, "-") || utf8.RuneCountInString(got) > max || !utf8.ValidString(got) || !norm.NFC.IsNormalString(got) || !kb.ValidSlug(got) {
		t.Errorf("%s: %q (%d code points, cap %d) is empty, ends in a hyphen or mark, or is invalid", name, got, utf8.RuneCountInString(got), max)
	}
}

func TestSlugTruncationScripts(t *testing.T) {
	words := map[string]string{
		"devanagari": "हिन्दी भाषा में लेख प्रकाशित करने की पूरी मार्गदर्शिका क्षेत्रीय संस्करण",
		"arabic":     "كيفية إعادة تعيين كلمة المرور الخاصة بحسابك في المنصة الجديدة خطوة بخطوة",
		"thai":       "วิธีการรีเซ็ตรหัสผ่านของคุณในระบบใหม่ทีละขั้นตอนอย่างละเอียด",
		"cjk mix":    "如何重置密码 ひらがなカタカナ 한국어 설정 guide 帮助中心 常见问题 账户 安全 设置 更新 订阅 付款 发票",
	}
	for name, title := range words {
		for _, max := range []int{kb.MaxSlugLen, 60, 20, 7} {
			got := kb.SlugifyCap(title, max)
			checkTruncated(t, name, got, max)
			if !wholeWordEnd(got, kb.SlugifyCap(title, 1000)) && !endsClean(got) {
				t.Errorf("%s: cut inside a word ends in a mark: %q", name, got)
			}
			if max >= 60 && len(strings.Split(strings.Trim(title, " "), " ")) > 1 {
				if i := strings.LastIndexByte(got, '-'); i < 0 && utf8.RuneCountInString(kb.SlugifyCap(title, 1000)) > max {
					t.Errorf("%s: multi-word title cut at %d without using a hyphen: %q", name, max, got)
				}
			}
		}
	}
}

func TestSlugTruncationCutsAtTheLastHyphen(t *testing.T) {
	s := strings.Repeat("a", 30) + "-" + strings.Repeat("b", 30) + "-" + strings.Repeat("c", 30)
	if got := kb.TruncateSlug(s, 80); got != strings.Repeat("a", 30)+"-"+strings.Repeat("b", 30) {
		t.Errorf("got %q", got)
	}
	short := "ab-" + strings.Repeat("c", 100)
	if got := kb.TruncateSlug(short, 80); got != "ab" {
		t.Errorf("a hyphen in the first half is still the cut: %q", got)
	}
}

func TestSlugTruncationExactLimitAndTrailingHyphen(t *testing.T) {
	exact := strings.Repeat("字", 79) + "字"
	if got := kb.TruncateSlug(exact, 80); got != exact || kb.TruncateSlug(exact+"-x", 80) != exact {
		t.Errorf("exact limit must be kept (also when a hyphen follows)")
	}
	s := strings.Repeat("a", 10) + "-" + strings.Repeat("b", 9) + "-" + "cc"
	if got := kb.TruncateSlug(s, 20); got != strings.Repeat("a", 10)+"-"+strings.Repeat("b", 9) {
		t.Errorf("hyphen right after the cut: %q", got)
	}
	if got := kb.TruncateSlug(strings.Repeat("a", 5)+"-"+strings.Repeat("b", 20), 6); got != "aaaaa" {
		t.Errorf("hyphen at the last kept position is trimmed: %q", got)
	}
}

func TestSlugTruncationOneLongWordDropsTrailingMarks(t *testing.T) {
	// ka + 40 x (consonant + virama + vowel sign) forms a long word: no cut may end in a mark, a virama, or split a conjunct.
	word := strings.Repeat("क्षि", 40)
	for max := 1; max <= 60; max++ {
		got := kb.TruncateSlug(word, max)
		if !endsClean(got) || utf8.RuneCountInString(got) > max || !kb.ValidSlug(got) {
			t.Fatalf("max %d: %q", max, got)
		}
		if strings.HasSuffix(got, "\u094d") {
			t.Fatalf("max %d ends in a virama", max)
		}
	}
	thai := strings.Repeat("ก็", 50) // ก + MAITAIKHU (Mn)
	for max := 1; max <= 40; max++ {
		if got := kb.TruncateSlug(thai, max); !endsClean(got) {
			t.Fatalf("thai max %d: %q", max, got)
		}
	}
	// the next rune is a mark: the base before it is not left without its mark
	if got := kb.TruncateSlug("abcde\u0301\u0301fgh", 5); got != "abcd" {
		t.Errorf("cluster split: %q", got)
	}
	if got := kb.TruncateSlug("é"+strings.Repeat("x", 100), 3); got != "éxx" {
		t.Errorf("got %q", got)
	}
}

func TestSlugTruncationCountsCodePointsOnNFC(t *testing.T) {
	nfd := norm.NFD.String(strings.Repeat("é", 100))
	nfc := norm.NFC.String(nfd)
	if got := kb.SlugifyCap(nfd, 80); got != strings.Repeat("é", 80) || got != kb.SlugifyCap(nfc, 80) {
		t.Errorf("NFD and NFC titles must give the same %d-character slug, got %q", 80, got)
	}
	// URL-encoded length is not capped: 60 CJK code points are 180 bytes.
	if got := kb.SlugifyCap(strings.Repeat("字", 100), 60); utf8.RuneCountInString(got) != 60 || len(got) != 180 {
		t.Errorf("code points, not bytes: %d", utf8.RuneCountInString(got))
	}
}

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
	if got := kb.TruncateSlug("कष‍ब"+strings.Repeat("क", 5), 3); strings.HasSuffix(got, "\u200d") {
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
