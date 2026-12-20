package kb_test

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/manish96170/draqen-api/internal/kb"
)

// B85-SLUGSCRIPT1: Unicode letters and digits are kept, spaces become hyphens, other characters are dropped, lower case, NFC.
func TestSlugifyKeepsTheNativeScript(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"كيفية إعادة تعيين كلمة المرور", "كيفية-إعادة-تعيين-كلمة-المرور"},
		{"如何重置密码", "如何重置密码"},
		{"パスワードの再設定 方法", "パスワードの再設定-方法"},
		{"Сброс пароля: Быстрый старт!", "сброс-пароля-быстрый-старт"},
		{"Café Crème 2024", "café-crème-2024"},
		{"Mixed Привет 世界 title", "mixed-привет-世界-title"},
		{"Straße", "straße"},
		{"???", kb.DefaultSlug},
		{"", kb.DefaultSlug},
		{"🙂 --", kb.DefaultSlug},
		{"हिन्दी में मदद", "हिन्दी-में-मदद"},
	} {
		got := kb.Slugify(tc.in)
		if got != tc.want || !kb.ValidSlug(got) {
			t.Errorf("Slugify(%q) = %q (valid %v), want %q", tc.in, got, kb.ValidSlug(got), tc.want)
		}
	}
}

func TestNFCAndNFDTitlesGiveOneSlug(t *testing.T) {
	nfc, nfd := norm.NFC.String("Crème brûlée à la carte"), norm.NFD.String("Crème brûlée à la carte")
	if nfc == nfd {
		t.Fatal("fixture: the two forms must differ")
	}
	a, b := kb.Slugify(nfc), kb.Slugify(nfd)
	if a != b || !norm.NFC.IsNormalString(a) {
		t.Fatalf("%q != %q", a, b)
	}
	if kb.NormalizeSlug(norm.NFD.String("café")) != "café" || kb.ValidSlug(norm.NFD.String("café")) {
		t.Fatal("a decomposed slug is normalised by NormalizeSlug and is not a stored slug")
	}
	// the uniqueness lookup compares NFC text: the NFD spelling of a taken slug is the same candidate
	taken := map[string]bool{a: true}
	free, ok := kb.NextFreeSlug(kb.NormalizeSlug(b), func(s string) bool { return taken[s] }, 0)
	if !ok || free != a+"-2" {
		t.Fatalf("%q %v", free, ok)
	}
}

func TestSuffixOnALongNativeSlugNeverSplitsACharacter(t *testing.T) {
	base := strings.Repeat("字", kb.MaxSlugLen)
	if !kb.ValidSlug(base) {
		t.Fatal("a slug of exactly MaxSlugLen characters is valid")
	}
	for _, n := range []int{2, 10, 1000} {
		got, ok := kb.WithSuffix(base, n)
		if !ok || !utf8.ValidString(got) || utf8.RuneCountInString(got) > kb.MaxSlugLen || !kb.ValidSlug(got) || !strings.HasSuffix(got, "-"+itoa(n)) {
			t.Fatalf("n=%d: %q", n, got)
		}
	}
	long := kb.Slugify(strings.Repeat("слово ", 60))
	if utf8.RuneCountInString(long) > kb.MaxSlugLen || !utf8.ValidString(long) || strings.HasSuffix(long, "-") {
		t.Fatalf("%q", long)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestPathEscapeSlugForTheWire(t *testing.T) {
	if got := kb.PathEscapeSlug("help/如何 重置"); got != "help/%E5%A6%82%E4%BD%95%20%E9%87%8D%E7%BD%AE" {
		t.Fatal(got)
	}
	if kb.PathEscapeSlug("plain-slug") != "plain-slug" {
		t.Fatal("ascii unchanged")
	}
}

func TestValidSlugRejectsUppercaseAndSymbols(t *testing.T) {
	for s, want := range map[string]bool{"Привет": false, "привет": true, "a_b": false, "日本語": true, "a--b": false, "-а": false} {
		if kb.ValidSlug(s) != want {
			t.Errorf("ValidSlug(%q) != %v", s, want)
		}
	}
}

// B85-SLUGSCRIPT1 (R2-P2-5): letters and digits are kept as they are (no transliteration), spaces and hyphens separate, EVERY other character is
// dropped without leaving a hyphen (zero-width characters inside a word included).
func TestSlugifyDropsOtherCharactersAndNeverTransliterates(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"a!b", "ab"}, {"foo\u200bbar", "foobar"}, {"foo\u200d bar", "foo-bar"}, {"v2.0 release", "v20-release"}, {"snake_case name", "snakecase-name"},
		{"Ærø på Łódź", "ærø-på-łódź"}, {"ıstanbul đồng", "ıstanbul-đồng"}, {"Straße", "straße"}, {"a - b", "a-b"}, {"a\tb\nc", "a-b-c"},
	} {
		if got := kb.Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValidSlugRejectsALoneOrLeadingCombiningMark(t *testing.T) {
	for s, want := range map[string]bool{"\u0301": false, "\u0301abc": false, "abc-\u0301def": false, "e\u0301": false /* NFD, not NFC */, "é": true, "हिन्दी": true} {
		if kb.ValidSlug(s) != want {
			t.Errorf("ValidSlug(%q) != %v", s, want)
		}
	}
}

// R3-P1-1: the suffix helpers take the cap: base+suffix never exceeds it and never splits a character.
func TestWithSuffixCapTruncatesTheBaseOnRuneBoundaries(t *testing.T) {
	for _, base := range []string{strings.Repeat("a", 60), strings.Repeat("字", 60)} {
		for _, n := range []int{2, 3, 10, 1000} {
			got, ok := kb.WithSuffixCap(base, n, 60)
			if !ok || utf8.RuneCountInString(got) > 60 || !utf8.ValidString(got) || !strings.HasSuffix(got, "-"+strconv.Itoa(n)) || !kb.ValidSlug(got) {
				t.Fatalf("%q n=%d: %q", base, n, got)
			}
		}
	}
	if got, _ := kb.WithSuffixCap(strings.Repeat("a", 60), 2, 80); got != strings.Repeat("a", 60)+"-2" {
		t.Fatalf("a cap of 80 leaves a 60 character base whole: %q", got)
	}
}
