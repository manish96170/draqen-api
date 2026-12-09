package aws

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/service/translate"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Detect translates each text to English with source "auto" and reports the source language Amazon Translate
// found (it has no detection endpoint). That bills the text. AWS gives no confidence, so Confidence is 0 (unknown).
func (a *Adapter) Detect(ctx context.Context, texts []string) ([]providers.Detection, error) {
	if len(texts) > maxDetectTexts {
		return nil, &Error{Class: providers.ErrTooLarge}
	}
	for _, t := range texts {
		if utf8.RuneCountInString(t) > a.maxChars {
			return nil, &Error{Class: providers.ErrTooLarge}
		}
	}
	src, tgt := "auto", "en"
	base := translate.TranslateTextInput{SourceLanguageCode: &src, TargetLanguageCode: &tgt}
	out := make([]providers.Detection, len(texts))
	for i, t := range texts {
		if strings.TrimSpace(t) == "" {
			continue
		}
		_, lang, err := a.one(ctx, base, t)
		if err != nil {
			return nil, err
		}
		out[i] = providers.Detection{Lang: lang}
	}
	return out, nil
}
