package libretranslate

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

type detectReq struct {
	Q      string `json:"q"`
	APIKey string `json:"api_key,omitempty"`
}

type detectItem struct {
	Language   string  `json:"language"`
	Confidence float64 `json:"confidence"`
}

// Detect asks /detect once per text (the endpoint takes one text) and returns the best candidate with the confidence
// scaled to 0..1. A blank text gives an empty Detection.
func (a *Adapter) Detect(ctx context.Context, texts []string) ([]providers.Detection, error) {
	if len(texts) > a.maxSegs {
		return nil, &Error{Class: providers.ErrTooLarge}
	}
	key, err := a.apiKey(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]providers.Detection, len(texts))
	for i, t := range texts {
		if strings.TrimSpace(t) == "" {
			continue
		}
		var items []detectItem
		if err := a.do(ctx, "POST", "/detect", detectReq{Q: t, APIKey: key}, &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			continue
		}
		best := items[0]
		for _, it := range items[1:] {
			if it.Confidence > best.Confidence {
				best = it
			}
		}
		out[i] = providers.Detection{Lang: best.Language, Confidence: min(1, max(0, best.Confidence/100))}
	}
	return out, nil
}
