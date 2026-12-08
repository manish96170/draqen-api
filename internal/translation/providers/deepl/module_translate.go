package deepl

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var glossaryIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

type translateReq struct {
	Text               []string `json:"text"`
	SourceLang         string   `json:"source_lang,omitempty"`
	TargetLang         string   `json:"target_lang"`
	TagHandling        string   `json:"tag_handling,omitempty"`
	IgnoreTags         []string `json:"ignore_tags,omitempty"`
	SplitSentences     string   `json:"split_sentences"`
	PreserveFormatting bool     `json:"preserve_formatting"`
	Formality          string   `json:"formality,omitempty"`
	GlossaryID         string   `json:"glossary_id,omitempty"`
}

type translateResp struct {
	Translations []struct {
		Detected string  `json:"detected_source_language"`
		Text     *string `json:"text"`
	} `json:"translations"`
}

// Translate sends the non-blank segments in one batch. Blank segments are returned as they are and not billed.
// In XML mode the F24 placeholders travel as tags: tag_handling=xml with <x> ignored (kept verbatim) and <r> runs
// translated in place. A reply with another number of translations than segments sent is providers.ErrBadResponse
// (transient); a missing translation of a non-blank segment fails that segment only.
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
	if err := a.do(ctx, "POST", "/v2/translate", body, &out); err != nil {
		return providers.Response{}, err
	}
	if len(out.Translations) != len(q) {
		return providers.Response{}, &Error{Class: errBadResponse}
	}
	fill(&resp, idx, q, out)
	return resp, nil
}

func buildRequest(r providers.Request, q []string) (translateReq, error) {
	tgt, err := TargetCode(r.Target)
	if err != nil {
		return translateReq{}, err
	}
	req := translateReq{Text: q, TargetLang: tgt, SplitSentences: "nonewlines", PreserveFormatting: true}
	if r.Source != "" {
		if req.SourceLang, err = SourceCode(r.Source); err != nil {
			return translateReq{}, err
		}
	}
	if r.Markup == providers.MarkupXML {
		req.TagHandling, req.IgnoreTags = "xml", []string{"x"}
	}
	switch r.Formality {
	case "":
	case "more":
		req.Formality = "prefer_more"
	case "less":
		req.Formality = "prefer_less"
	default:
		return translateReq{}, &Error{Class: providers.ErrUnsupported}
	}
	if r.NativeGlossaryID != "" {
		if r.Source == "" || !glossaryIDRe.MatchString(r.NativeGlossaryID) {
			return translateReq{}, &Error{Class: providers.ErrUnsupported}
		}
		req.GlossaryID = r.NativeGlossaryID
	}
	return req, nil
}

func fill(resp *providers.Response, idx []int, q []string, out translateResp) {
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
		resp.BilledChars += utf8.RuneCountInString(q[j])
	}
}
