package conformance

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/aiprov"
)

// AIProvSubject is what an aiprov factory returns. Model is used for Complete and EmbedModel for Embed (both default "conformance-model").
type AIProvSubject struct {
	Provider   aiprov.Provider
	Model      string
	EmbedModel string
}

// RunAIProv runs the AI provider suite (portability.md 3.10) against the adapter the factory builds.
func RunAIProv(t *testing.T, f Factory[AIProvSubject]) {
	t.Helper()
	execute(tRunner{t}, f, func(s AIProvSubject) ports.Caps { return s.Provider.Caps() }, aiProvCases())
}

func aiCase(name string, fn func(t T, p aiprov.Provider, model, embed string)) Case[AIProvSubject] {
	return Case[AIProvSubject]{Name: name, Run: func(t T, s AIProvSubject) {
		m, e := orDefault(s.Model), orDefault(s.EmbedModel)
		fn(t, s.Provider, m, e)
	}}
}

func orDefault(m string) string {
	if m == "" {
		return "conformance-model"
	}
	return m
}

func userReq(model, text string) aiprov.CompleteReq {
	return aiprov.CompleteReq{Model: model, MaxTokens: 64, Messages: []aiprov.Message{{Role: aiprov.RoleUser, Content: text}}}
}

func aiProvCases() []Case[AIProvSubject] {
	return append(aiCompleteCases(), aiEmbedCases()...)
}

func aiCompleteCases() []Case[AIProvSubject] {
	return []Case[AIProvSubject]{
		aiCase("provider caps and probe", func(t T, p aiprov.Provider, _, _ string) {
			probeAndCaps(t, p, aiprov.KnownCaps(), nil)
		}),
		aiCase("complete result", func(t T, p aiprov.Provider, m, _ string) {
			r := userReq(m, "hello there")
			r.Messages = append([]aiprov.Message{{Role: aiprov.RoleSystem, Content: "be brief"}}, r.Messages...)
			got, err := p.Complete(bg(), r)
			noErr(t, err, "complete")
			if got.Text == "" || got.InputTokens < 0 || got.OutputTokens < 0 || (got.FinishReason != aiprov.FinishStop && got.FinishReason != aiprov.FinishLength) {
				t.Errorf("result %+v", got)
			}
		}),
		aiCase("json mode returns one json document", func(t T, p aiprov.Provider, m, _ string) {
			r := userReq(m, "hello")
			r.JSON, r.MaxTokens = true, 256
			got, err := p.Complete(bg(), r)
			noErr(t, err, "complete")
			if got.FinishReason == aiprov.FinishStop && !json.Valid([]byte(got.Text)) {
				t.Errorf("json mode text is not JSON: %q", got.Text)
			}
		}),
		aiCase("invalid requests are refused without echoing content", func(t T, p aiprov.Provider, m, _ string) {
			secret := "content-" + uniq()
			ok := userReq(m, secret)
			mut := func(f func(r *aiprov.CompleteReq)) aiprov.CompleteReq {
				r := ok
				r.Messages = append([]aiprov.Message(nil), ok.Messages...)
				f(&r)
				return r
			}
			bad := []aiprov.CompleteReq{
				mut(func(r *aiprov.CompleteReq) { r.Model = "" }),
				mut(func(r *aiprov.CompleteReq) { r.Messages = nil }),
				mut(func(r *aiprov.CompleteReq) { r.MaxTokens = 0 }),
				mut(func(r *aiprov.CompleteReq) { r.MaxTokens = aiprov.MaxCompleteTokens + 1 }),
				mut(func(r *aiprov.CompleteReq) { r.Messages[0].Role = aiprov.RoleAssistant }),
				mut(func(r *aiprov.CompleteReq) { r.Messages[0].Role = "robot" }),
				mut(func(r *aiprov.CompleteReq) { r.Messages[0].Content = "" }),
				mut(func(r *aiprov.CompleteReq) { r.Messages = make([]aiprov.Message, aiprov.MaxMessages+1) }),
			}
			for i, r := range bad {
				_, err := p.Complete(bg(), r)
				kindIs(t, err, ports.KindInvalid)
				if err != nil && strings.Contains(err.Error(), secret) {
					t.Errorf("case %d: error text carries request content", i)
				}
			}
		}),
		aiCase("cancelled context", func(t T, p aiprov.Provider, m, e string) {
			ctx, cancel := context.WithCancel(bg())
			cancel()
			_, err := p.Complete(ctx, userReq(m, "x"))
			kindIs(t, err, ports.KindTimeout)
			_, err = p.Embed(ctx, e, []string{"x"})
			kindIs(t, err, ports.KindTimeout)
		}),
	}
}

func aiEmbedCases() []Case[AIProvSubject] {
	return []Case[AIProvSubject]{
		aiCase("embed shape and stable dimension", func(t T, p aiprov.Provider, _, e string) {
			got, err := p.Embed(bg(), e, []string{"alpha", "beta", "gamma"})
			noErr(t, err, "embed")
			if len(got) != 3 || len(got[0]) == 0 {
				t.Fatalf("got %d vectors", len(got))
			}
			for _, v := range got {
				for _, x := range v {
					if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
						t.Fatalf("vector holds NaN or Inf")
					}
				}
				if len(v) != len(got[0]) {
					t.Errorf("dimension %d differs from %d", len(v), len(got[0]))
				}
			}
			one, err := p.Embed(bg(), e, []string{"delta"})
			if err != nil || len(one) != 1 || len(one[0]) != len(got[0]) {
				t.Errorf("dimension changed between calls: %v", err)
			}
		}),
		aiCase("embed invalid inputs", func(t T, p aiprov.Provider, _, e string) {
			big := strings.Repeat("x", aiprov.MaxEmbedInputBytes+1)
			many := make([]string, aiprov.MaxEmbedInputs+1)
			for i := range many {
				many[i] = "x"
			}
			for _, in := range [][]string{nil, {}, {""}, {"ok", ""}, {big}, many} {
				_, err := p.Embed(bg(), e, in)
				kindIs(t, err, ports.KindInvalid)
			}
			_, err := p.Embed(bg(), "", []string{"x"})
			kindIs(t, err, ports.KindInvalid)
		}),
	}
}
