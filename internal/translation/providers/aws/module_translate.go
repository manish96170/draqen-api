package aws

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/service/translate"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var termNameRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Translate sends one TranslateText call per non-blank segment, at most Concurrency at a time. Blank segments come
// back as they are and are not billed. A failed segment keeps its own error class in Errs; only a caller cancel or
// a request the adapter refuses fails the whole batch. Text, source and target are never put in an error.
func (a *Adapter) Translate(ctx context.Context, r providers.Request) (providers.Response, error) {
	resp := providers.Response{Segments: append([]string(nil), r.Segments...)}
	var idx []int
	chars := 0
	for i, s := range r.Segments {
		if strings.TrimSpace(s) != "" {
			idx, chars = append(idx, i), chars+utf8.RuneCountInString(s)
		}
	}
	if len(idx) == 0 {
		return resp, nil
	}
	if len(idx) > a.maxSegs || chars > a.maxChars {
		return providers.Response{}, &Error{Class: providers.ErrTooLarge}
	}
	in, err := baseInput(r)
	if err != nil {
		return providers.Response{}, err
	}
	resp.Detected = make([]string, len(resp.Segments))
	resp.Errs = make([]error, len(resp.Segments))
	a.fanOut(ctx, r.Segments, idx, in, &resp)
	if err := ctx.Err(); err != nil {
		return providers.Response{}, mapError(ctx, err)
	}
	if !slices.ContainsFunc(resp.Errs, func(e error) bool { return e != nil }) {
		resp.Errs = nil
	}
	return resp, nil
}

func baseInput(r providers.Request) (translate.TranslateTextInput, error) {
	tgt, err := Code(r.Target)
	if err != nil {
		return translate.TranslateTextInput{}, err
	}
	src := "auto"
	if r.Source != "" {
		if src, err = Code(r.Source); err != nil {
			return translate.TranslateTextInput{}, err
		}
	}
	in := translate.TranslateTextInput{SourceLanguageCode: &src, TargetLanguageCode: &tgt}
	if r.NativeGlossaryID != "" {
		if !termNameRe.MatchString(r.NativeGlossaryID) {
			return in, &Error{Class: providers.ErrUnsupported}
		}
		in.TerminologyNames = []string{r.NativeGlossaryID}
	}
	return in, nil
}

func (a *Adapter) fanOut(ctx context.Context, segs []string, idx []int, base translate.TranslateTextInput, resp *providers.Response) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, a.conc)
	for _, i := range idx {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			text, det, err := a.one(ctx, base, segs[i])
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				resp.Errs[i] = err
				return
			}
			resp.Segments[i], resp.Detected[i] = text, det
			resp.BilledChars += utf8.RuneCountInString(segs[i])
		}()
	}
	wg.Wait()
}

func (a *Adapter) one(ctx context.Context, base translate.TranslateTextInput, text string) (string, string, error) {
	in := base
	in.Text = &text
	cctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	out, err := a.api.TranslateText(cctx, &in)
	if err != nil {
		return "", "", mapError(ctx, err)
	}
	if out == nil || out.TranslatedText == nil || *out.TranslatedText == "" {
		return "", "", &Error{Class: errBadResponse}
	}
	det := ""
	if out.SourceLanguageCode != nil {
		det = strings.ToLower(*out.SourceLanguageCode)
	}
	return *out.TranslatedText, det, nil
}
