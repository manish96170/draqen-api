package translation

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

const maxProviderDetectRunes = 2000

// chooseProviders lists the providers and keeps those that may receive text under the privacy setting (RULE-22).
func (j *job) chooseProviders(ctx context.Context) error {
	refs, err := j.s.d.Providers.Providers(ctx, j.ws)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return ErrProviderUnavail
	}
	for _, r := range refs {
		if j.set.ExternalAllowed || r.Caps.LocalOnly {
			j.refs = append(j.refs, r)
		}
	}
	if len(j.refs) == 0 {
		return ErrPrivacyBlocked
	}
	j.mode = modeOf(j.refs[0])
	return nil
}

// sourceLang resolves the source language in the order of RULE-4: request, content, local detector, provider detection. "" means the
// provider auto-detects.
func (j *job) sourceLang(ctx context.Context, ex *segment.Extraction) string {
	switch {
	case j.ci.reqSource != "":
		return j.ci.reqSource
	case j.ci.contentSource != "":
		return j.ci.contentSource
	}
	parts := make([]string, 0, len(ex.Blocks))
	for _, b := range ex.Blocks {
		parts = append(parts, stripTokens(b.Source))
	}
	text := strings.Join(parts, "\n")
	if d := j.s.d.Detector(text); d.Lang != "" {
		return d.Lang
	}
	return j.providerDetect(ctx, text)
}

// providerDetect asks the first eligible provider that detects. Privacy was applied to the provider list already (the text only goes
// where translation may go); a failure leaves the language to the translation call.
func (j *job) providerDetect(ctx context.Context, text string) string {
	if !j.set.DetectLanguage {
		return ""
	}
	if r := []rune(text); len(r) > maxProviderDetectRunes {
		text = string(r[:maxProviderDetectRunes])
	}
	for _, r := range j.refs {
		if !r.Caps.Detects || r.Detect == nil {
			continue
		}
		if ds, err := r.Detect(ctx, []string{text}); err == nil && len(ds) > 0 && ds[0].Lang != "" {
			return ds[0].Lang
		}
	}
	return ""
}

// langRefs drops the providers whose language list lacks the pair (RULE-5). A provider whose list cannot be read stays.
func (j *job) langRefs(ctx context.Context) error {
	if len(j.refs) == 0 {
		return nil
	}
	kept := j.refs[:0:0]
	for _, r := range j.refs {
		if supportsPair(ctx, r, j.src, j.tgt) {
			kept = append(kept, r)
		}
	}
	if len(kept) == 0 {
		return ErrBadLanguage
	}
	j.refs = kept
	return nil
}

func supportsPair(ctx context.Context, r ProviderRef, src, tgt string) bool {
	if r.Caps.Langs == nil {
		return true
	}
	ls, err := r.Caps.Langs(ctx)
	if err != nil {
		return true
	}
	return hasLang(ls, tgt) && (src == "" || hasLang(ls, src))
}

func hasLang(ls []string, l string) bool {
	for _, x := range ls {
		if baseLang(x) == baseLang(l) {
			return true
		}
	}
	return false
}
