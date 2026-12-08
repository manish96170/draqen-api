package deepl

import (
	"context"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var shapeRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// targets maps lower-case BCP-47 tags to DeepL target codes where the plain upper-cased base is not right.
// English and Portuguese need a variant; Chinese scripts are explicit; Norwegian maps to NB.
var targets = map[string]string{
	"en": "EN-US", "en-us": "EN-US", "en-ca": "EN-US", "en-gb": "EN-GB", "en-au": "EN-GB", "en-nz": "EN-GB",
	"en-ie": "EN-GB", "en-in": "EN-GB", "en-za": "EN-GB",
	"pt": "PT-BR", "pt-br": "PT-BR", "pt-pt": "PT-PT", "pt-ao": "PT-PT", "pt-mz": "PT-PT",
	"zh": "ZH-HANS", "zh-cn": "ZH-HANS", "zh-sg": "ZH-HANS", "zh-hans": "ZH-HANS", "zh-hans-cn": "ZH-HANS",
	"zh-tw": "ZH-HANT", "zh-hk": "ZH-HANT", "zh-mo": "ZH-HANT", "zh-hant": "ZH-HANT", "zh-hant-tw": "ZH-HANT",
	"no": "NB", "nn": "NB", "nb": "NB",
}

// TargetCode maps a BCP-47 tag to a DeepL target_lang. Other tags map to the upper-cased base language. A malformed
// tag is providers.ErrBadLang.
func TargetCode(tag string) (string, error) {
	if !shapeRe.MatchString(tag) {
		return "", &Error{Class: providers.ErrBadLang}
	}
	l := strings.ToLower(tag)
	if c, ok := targets[l]; ok {
		return c, nil
	}
	base, _, _ := strings.Cut(l, "-")
	if c, ok := targets[base]; ok {
		return c, nil
	}
	return strings.ToUpper(base), nil
}

// SourceCode maps a BCP-47 tag to a DeepL source_lang: the upper-cased base language (DeepL takes no region there).
func SourceCode(tag string) (string, error) {
	if !shapeRe.MatchString(tag) {
		return "", &Error{Class: providers.ErrBadLang}
	}
	base, _, _ := strings.Cut(strings.ToLower(tag), "-")
	switch base {
	case "no", "nn":
		base = "nb"
	}
	return strings.ToUpper(base), nil
}

// languages is Caps.Langs: the target languages DeepL reports, lower-cased.
func (a *Adapter) languages(ctx context.Context) ([]string, error) {
	var items []struct {
		Language string `json:"language"`
	}
	if err := a.do(ctx, "GET", "/v2/languages?type=target", nil, &items); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Language != "" {
			out = append(out, strings.ToLower(it.Language))
		}
	}
	return out, nil
}
