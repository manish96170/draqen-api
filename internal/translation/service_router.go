package translation

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// callError is a failed provider call. It keeps the class and nothing of the provider's message: that text may carry segment text.
type callError struct{ class providers.Class }

func (e *callError) Error() string { return "translation: provider call failed" }

var errTooLong = errors.New("translation: segment exceeds the provider request size")

// router is the glossary.Translator of one provider for one segment: caps, reservation, the provider chain, billing.
type router struct {
	st     *state
	ref    ProviderRef
	policy providers.Policy
}

// Translate sends one protected text to the provider. The budget is reserved before the first call to the provider (RULE-6).
func (r *router) Translate(ctx context.Context, text string, _ glossary.Request) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if utf8.RuneCountInString(text) > r.ref.Caps.MaxCharsPerReq {
		return "", errTooLong
	}
	if r.st.isDown(r.ref) {
		return "", &callError{class: providers.ClassUnsupported}
	}
	if err := r.st.reserve(ctx, r.ref); err != nil {
		return "", err
	}
	in := providers.Input{Policy: r.policy, Request: providers.Request{
		Segments: []string{text}, Source: r.st.j.src, Target: r.st.j.tgt, Markup: r.ref.Caps.Markup}}
	res, err := r.ref.Chain.Translate(ctx, in)
	if err == nil && len(res.Errs) == 1 && res.Errs[0] == nil && len(res.Segments) == 1 {
		var n int64
		for _, b := range res.Billed {
			n += int64(b)
		}
		r.st.bill(r.ref, n) // the provider charged it, even if the caller went away meanwhile
		return res.Segments[0], ctx.Err()
	}
	if cerr := ctx.Err(); cerr != nil {
		return "", cerr
	}
	if len(res.Errs) == 1 && res.Errs[0] != nil {
		err = res.Errs[0]
	}
	cls := providers.Classify(err)
	r.st.fail(r.ref, err, cls)
	return "", &callError{class: cls}
}
