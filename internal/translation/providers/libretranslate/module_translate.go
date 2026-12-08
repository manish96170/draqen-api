package libretranslate

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

type translateReq struct {
	Q            []string `json:"q"`
	Source       string   `json:"source"`
	Target       string   `json:"target"`
	Format       string   `json:"format"`
	Alternatives int      `json:"alternatives"`
	APIKey       string   `json:"api_key,omitempty"`
}

type translateResp struct {
	Translated []*string `json:"translatedText"`
	Detected   []struct {
		Language   string  `json:"language"`
		Confidence float64 `json:"confidence"`
	} `json:"detectedLanguage"`
}

// Translate sends the non-blank segments in one batch. Blank segments are returned as they are and not billed.
// A reply with another number of translations than segments sent is providers.ErrBadResponse (transient); an empty
// translation of a non-blank segment fails that segment only. Request.Formality and NativeGlossaryID are ignored:
// LibreTranslate has neither.
func (a *Adapter) Translate(ctx context.Context, r providers.Request) (providers.Response, error) {
	resp := providers.Response{Segments: append([]string(nil), r.Segments...)}
	var idx []int
	var q []string
	chars := 0
	for i, s := range r.Segments {
		if strings.TrimSpace(s) != "" {
			idx, q, chars = append(idx, i), append(q, s), chars+utf8.RuneCountInString(s)
		}
	}
	if len(q) == 0 {
		return resp, nil
	}
	if len(q) > a.maxSegs || chars > a.maxChars {
		return providers.Response{}, &Error{Class: providers.ErrTooLarge}
	}
	body, err := a.buildRequest(ctx, r, q)
	if err != nil {
		return providers.Response{}, err
	}
	var out translateResp
	if err := a.do(ctx, "POST", "/translate", body, &out); err != nil {
		return providers.Response{}, err
	}
	if len(out.Translated) != len(q) {
		return providers.Response{}, &Error{Class: errBadResponse}
	}
	a.fill(&resp, idx, q, out)
	return resp, nil
}

func (a *Adapter) buildRequest(ctx context.Context, r providers.Request, q []string) (translateReq, error) {
	src := "auto"
	if r.Source != "" {
		c, err := Code(r.Source)
		if err != nil {
			return translateReq{}, err
		}
		src = c
	}
	tgt, err := Code(r.Target)
	if err != nil {
		return translateReq{}, err
	}
	key, err := a.apiKey(ctx)
	if err != nil {
		return translateReq{}, err
	}
	f := "text"
	if r.Markup == providers.MarkupXML {
		f = "html"
	}
	return translateReq{Q: q, Source: src, Target: tgt, Format: f, APIKey: key}, nil
}

func (a *Adapter) fill(resp *providers.Response, idx []int, q []string, out translateResp) {
	det := len(out.Detected) == len(q)
	if det {
		resp.Detected = make([]string, len(resp.Segments))
	}
	for j, i := range idx {
		if det {
			resp.Detected[i] = out.Detected[j].Language
		}
		t := out.Translated[j]
		if t == nil || *t == "" {
			if resp.Errs == nil {
				resp.Errs = make([]error, len(resp.Segments))
			}
			resp.Errs[i] = &Error{Class: errBadResponse}
			continue
		}
		resp.Segments[i] = *t
		resp.BilledChars += utf8.RuneCountInString(q[j])
	}
}
