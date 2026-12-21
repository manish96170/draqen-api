package category_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

// R2-P2-6: a generated slug is always accepted when it is resubmitted as an explicit slug (one definition, the contract's 60 characters).
func TestGeneratedSlugIsAlwaysAValidExplicitSlug(t *testing.T) {
	for _, name := range []string{strings.Repeat("字", 25), strings.Repeat("字", 100), strings.Repeat("слово ", 15), strings.Repeat("a", 110), "Café Crème", "如何重置密码 帮助中心 常见问题 账户 安全 设置 更新 订阅 付款 发票 退款 联系 支持", "x"} {
		g := category.GeneratedSlug(name)
		if !category.ValidExplicitSlug(g) || utf8.RuneCountInString(g) > category.MaxExplicitSlugLen || !utf8.ValidString(g) {
			t.Errorf("%q: generated %q (%d chars) is not an accepted explicit slug", name, g, utf8.RuneCountInString(g))
		}
		in, err := category.ValidateCreate(category.CreateInput{Name: name, Slug: g})
		if err != nil || in.Slug != g {
			t.Errorf("%q: resubmitting %q: %v", name, g, err)
		}
	}
	if !category.ValidExplicitSlug(strings.Repeat("字", 60)) || category.ValidExplicitSlug(strings.Repeat("字", 61)) {
		t.Error("the cap is 60 characters, not bytes")
	}
}

// R3-P1-1: collision suffixing keeps the category cap: a 60-character base colliding gets -2 and -3, each at most 60 characters, and each is
// accepted when resubmitted as an explicit slug (also for a CJK slug at the cap).
func TestCollisionSuffixesStayWithinTheCategoryCap(t *testing.T) {
	for _, base := range []string{strings.Repeat("a", category.MaxExplicitSlugLen), strings.Repeat("字", category.MaxExplicitSlugLen), strings.Repeat("слово-", 9) + "слов"} {
		taken := map[string]bool{}
		for i, want := range []string{base, "-2", "-3"} {
			got, ok := category.NextFreeCategoryPath(base, func(p string) bool { return taken[p] })
			if !ok || utf8.RuneCountInString(got) > category.MaxExplicitSlugLen || !category.ValidExplicitSlug(got) {
				t.Fatalf("%q round %d: %q (%d chars) ok=%v", base, i, got, utf8.RuneCountInString(got), ok)
			}
			if i > 0 && !strings.HasSuffix(got, want) {
				t.Fatalf("round %d: %q does not end with %q", i, got, want)
			}
			taken[got] = true
		}
		for _, c := range category.PathCandidates(base) {
			if utf8.RuneCountInString(c) > category.MaxExplicitSlugLen {
				t.Fatalf("candidate %q has %d characters", c, utf8.RuneCountInString(c))
			}
		}
	}
}

func TestGeneratedSlugTruncatesGraphemeSafelyAtSixty(t *testing.T) {
	for _, name := range []string{strings.Repeat("क्षि", 40), strings.Repeat("हिन्दी भाषा ", 15), strings.Repeat("ก็", 80), strings.Repeat("كلمة المرور ", 12)} {
		g := category.GeneratedSlug(name)
		r := []rune(g)
		if len(r) == 0 || len(r) > 60 || g[len(g)-1] == '-' || !category.ValidExplicitSlug(g) {
			t.Errorf("%q: %q", name, g)
		}
	}
}

func TestGeneratedSlugCutInsideAWordEndsOnABaseLetter(t *testing.T) {
	for _, name := range []string{strings.Repeat("क्षि", 40), strings.Repeat("ก็", 80)} {
		g := []rune(category.GeneratedSlug(name))
		if len(g) > 60 || unicode.IsMark(g[len(g)-1]) {
			t.Errorf("%q: %q", name, string(g))
		}
	}
}
