package google

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

type translateReq struct {
	Contents []string `json:"contents"`
	MimeType string   `json:"mimeType"`
	Source   string   `json:"sourceLanguageCode,omitempty"`
	Target   string   `json:"targetLanguageCode"`
}

type translateResp struct {
	Translations []struct {
		Text     *string `json:"translatedText"`
		Detected string  `json:"detectedLanguageCode"`
	} `json:"translations"`
}

// Translate sends the non-blank segments in one :translateText call. Blank segments come back as they are and are
// not billed. In XML mode the F24 placeholders travel as translate="no" spans and are mapped back. A reply with
// another number of translations than sent is a transient bad response; a missing translation fails that segment.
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
	body, err := buildRequest(r, q)
	if err != nil {
		return providers.Response{}, err
	}
	var out translateResp
	if err := a.do(ctx, "POST", a.parent+":translateText", body, &out); err != nil {
		return providers.Response{}, err
	}
	if len(out.Translations) != len(q) {
		return providers.Response{}, &Error{Class: errBadResponse}
	}
	a.fill(&resp, idx, q, out, r.Markup == providers.MarkupXML)
	return resp, nil
}

func buildRequest(r providers.Request, q []string) (translateReq, error) {
	if r.NativeGlossaryID != "" {
		return translateReq{}, &Error{Class: providers.ErrUnsupported}
	}
	tgt, err := Code(r.Target)
	if err != nil {
		return translateReq{}, err
	}
	req := translateReq{Contents: q, MimeType: "text/plain", Target: tgt}
	if r.Source != "" {
		if req.Source, err = Code(r.Source); err != nil {
			return translateReq{}, err
		}
	}
	if r.Markup == providers.MarkupXML {
		req.MimeType = "text/html"
		req.Contents = make([]string, len(q))
		for i, s := range q {
			req.Contents[i] = toHTML(s)
		}
	}
	return req, nil
}

func (a *Adapter) fill(resp *providers.Response, idx []int, q []string, out translateResp, xml bool) {
	resp.Detected = make([]string, len(resp.Segments))
	for j, i := range idx {
		t := out.Translations[j]
		resp.Detected[i] = strings.ToLower(t.Detected)
		if t.Text == nil || *t.Text == "" {
			if resp.Errs == nil {
				resp.Errs = make([]error, len(resp.Segments))
			}
			resp.Errs[i] = &Error{Class: errBadResponse}
			continue
		}
		resp.Segments[i] = *t.Text
		if xml {
			resp.Segments[i] = fromHTML(*t.Text)
		}
		resp.BilledChars += utf8.RuneCountInString(q[j])
	}
}
