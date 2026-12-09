package bedrock

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const maxOutputTokens = 32768

// Translate sends the non-blank segments as one Converse call and parses the JSON reply strictly. Blank segments come
// back as they are and are not billed. A reply that does not carry exactly the items sent is a transient bad
// response for the whole batch. Prompt and reply are never put in an error or logged.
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
	in, err := a.input(r, q, chars)
	if err != nil {
		return providers.Response{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	out, err := a.api.Converse(cctx, in)
	if err != nil {
		return providers.Response{}, mapError(ctx, err)
	}
	texts, err := parseReply(out, len(q))
	if err != nil {
		return providers.Response{}, err
	}
	for j, i := range idx {
		if texts[j] == "" {
			if resp.Errs == nil {
				resp.Errs = make([]error, len(resp.Segments))
			}
			resp.Errs[i] = &Error{Class: errBadResponse}
			continue
		}
		resp.Segments[i] = texts[j]
		resp.BilledChars += utf8.RuneCountInString(q[j])
	}
	resp.CostMicros = a.cost(out.Usage)
	return resp, nil
}

func (a *Adapter) input(r providers.Request, q []string, chars int) (*bedrockruntime.ConverseInput, error) {
	if r.NativeGlossaryID != "" || (r.Formality != "" && r.Formality != "more" && r.Formality != "less") {
		return nil, &Error{Class: providers.ErrUnsupported}
	}
	if !shapeRe.MatchString(r.Target) || (r.Source != "" && !shapeRe.MatchString(r.Source)) {
		return nil, &Error{Class: providers.ErrBadLang}
	}
	msg, err := userMessage(q)
	if err != nil {
		return nil, &Error{Class: errBadResponse}
	}
	// maxTok is capped at maxOutputTokens, so the int32 conversion cannot overflow.
	maxTok := int32(min(chars*3/2+64*len(q)+256, maxOutputTokens)) //nolint:gosec // G115: capped above
	return &bedrockruntime.ConverseInput{
		ModelId: aws.String(a.model),
		System:  []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: system(r.Source, r.Target, r.Formality, r.Hint)}},
		Messages: []types.Message{{Role: types.ConversationRoleUser,
			Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: msg}}}},
		InferenceConfig: &types.InferenceConfiguration{Temperature: aws.Float32(0), MaxTokens: aws.Int32(maxTok)},
	}, nil
}

// cost is the price of the tokens used in micro-USD, rounded up; nil when no price is configured or no usage came back.
func (a *Adapter) cost(u *types.TokenUsage) *int64 {
	if u == nil || u.InputTokens == nil || u.OutputTokens == nil || a.price == (Price{}) {
		return nil
	}
	const mtok = 1_000_000
	c := (int64(*u.InputTokens)*a.price.InputMicrosPerMTok + int64(*u.OutputTokens)*a.price.OutputMicrosPerMTok + mtok - 1) / mtok
	return &c
}
