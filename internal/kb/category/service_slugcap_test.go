package category_test

import (
	"strings"
	"testing"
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
