package libretranslate

import (
	"context"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var shapeRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// special maps the BCP-47 forms that differ from the plain base language to LibreTranslate codes.
var special = map[string]string{
	"zh": "zh-Hans", "zh-cn": "zh-Hans", "zh-sg": "zh-Hans", "zh-hans": "zh-Hans", "zh-hans-cn": "zh-Hans",
	"zh-tw": "zh-Hant", "zh-hk": "zh-Hant", "zh-mo": "zh-Hant", "zh-hant": "zh-Hant", "zh-hant-tw": "zh-Hant",
	"pt-br": "pt-BR", "no": "nb", "nn": "nb", "iw": "he", "fil": "tl",
}

// Code maps a BCP-47 tag to the LibreTranslate language code: a region is dropped except for the Chinese scripts and
// pt-BR. An empty or malformed tag is providers.ErrBadLang.
func Code(tag string) (string, error) {
	if !shapeRe.MatchString(tag) {
		return "", &Error{Class: providers.ErrBadLang}
	}
	l := strings.ToLower(tag)
	if c, ok := special[l]; ok {
		return c, nil
	}
	base, _, _ := strings.Cut(l, "-")
	if c, ok := special[base]; ok {
		return c, nil
	}
	return base, nil
}

type langItem struct {
	Code string `json:"code"`
}

// languages is Caps.Langs: the codes the instance reports.
func (a *Adapter) languages(ctx context.Context) ([]string, error) {
	var items []langItem
	if err := a.do(ctx, "GET", "/languages", nil, &items); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Code != "" {
			out = append(out, it.Code)
		}
	}
	return out, nil
}
