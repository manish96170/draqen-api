package google

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var shapeRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Code maps a BCP-47 tag to a Cloud Translation language code: the base language, except Chinese, which keeps its
// script (zh-CN simplified, zh-TW traditional). A malformed tag is providers.ErrBadLang.
func Code(tag string) (string, error) {
	if !shapeRe.MatchString(tag) {
		return "", &Error{Class: providers.ErrBadLang}
	}
	l := strings.ToLower(tag)
	base, rest, _ := strings.Cut(l, "-")
	if base == "zh" {
		if strings.Contains(rest, "tw") || strings.Contains(rest, "hk") || strings.Contains(rest, "mo") || strings.Contains(rest, "hant") {
			return "zh-TW", nil
		}
		return "zh-CN", nil
	}
	return base, nil
}

// languages is Caps.Langs: the target languages Google reports, lower-cased.
func (a *Adapter) languages(ctx context.Context) ([]string, error) {
	var out struct {
		Languages []struct {
			Code   string `json:"languageCode"`
			Target bool   `json:"supportTarget"`
		} `json:"languages"`
	}
	if err := a.do(ctx, "GET", a.parent+"/supportedLanguages", nil, &out); err != nil {
		return nil, err
	}
	res := make([]string, 0, len(out.Languages))
	for _, l := range out.Languages {
		if l.Code != "" && l.Target {
			res = append(res, strings.ToLower(l.Code))
		}
	}
	return res, nil
}

// Detect asks :detectLanguage once per text (the API takes one content per call), up to 32 texts.
func (a *Adapter) Detect(ctx context.Context, texts []string) ([]providers.Detection, error) {
	if len(texts) > maxDetectTexts {
		return nil, &Error{Class: providers.ErrTooLarge}
	}
	out := make([]providers.Detection, len(texts))
	for i, t := range texts {
		if utf8.RuneCountInString(t) > a.maxChars {
			return nil, &Error{Class: providers.ErrTooLarge}
		}
		if strings.TrimSpace(t) == "" {
			continue
		}
		var r struct {
			Languages []struct {
				Code       string  `json:"languageCode"`
				Confidence float64 `json:"confidence"`
			} `json:"languages"`
		}
		body := map[string]string{"content": t, "mimeType": "text/plain"}
		if err := a.do(ctx, "POST", a.parent+":detectLanguage", body, &r); err != nil {
			return nil, err
		}
		if len(r.Languages) == 0 || r.Languages[0].Code == "" {
			return nil, &Error{Class: errBadResponse}
		}
		out[i] = providers.Detection{Lang: strings.ToLower(r.Languages[0].Code), Confidence: r.Languages[0].Confidence}
	}
	return out, nil
}
