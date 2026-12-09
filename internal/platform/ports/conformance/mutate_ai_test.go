package conformance

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/aiprov"
)

type aip = aiprov.Provider

// mutAI wraps a good provider and replaces one behaviour.
type mutAI struct {
	aip
	cmp   func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error)
	emb   func(n aip, c context.Context, m string, in []string) ([][]float32, error)
	probe func() error
}

func (m *mutAI) Complete(c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
	if m.cmp != nil {
		return m.cmp(m.aip, c, r)
	}
	return m.aip.Complete(c, r)
}

func (m *mutAI) Embed(c context.Context, model string, in []string) ([][]float32, error) {
	if m.emb != nil {
		return m.emb(m.aip, c, model, in)
	}
	return m.aip.Embed(c, model, in)
}

func (m *mutAI) Probe(c context.Context) error {
	if m.probe != nil {
		return m.probe()
	}
	return m.aip.Probe(c)
}

type aiMut struct {
	m    *mutAI
	want []string
}

func aiCompleteMutations() map[string]aiMut {
	return map[string]aiMut{
		"json mode ignored": {&mutAI{cmp: func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
			r.JSON = false
			return n.Complete(c, r)
		}}, []string{"json mode returns one json document"}},
		"zero max tokens accepted": {&mutAI{cmp: func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
			r.MaxTokens = max(r.MaxTokens, 1)
			return n.Complete(c, r)
		}}, []string{"invalid requests are refused without echoing content"}},
		"error text echoes the request": {&mutAI{cmp: func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
			resp, err := n.Complete(c, r)
			if err != nil && len(r.Messages) > 0 {
				err = &ports.Error{Kind: ports.KindInvalid, Port: "aiprov", Detail: r.Messages[0].Content}
			}
			return resp, err
		}}, []string{"invalid requests are refused without echoing content"}},
		"unknown finish reason": {&mutAI{cmp: func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
			resp, err := n.Complete(c, r)
			resp.FinishReason = "done"
			return resp, err
		}}, []string{"complete result"}},
		"empty answer": {&mutAI{cmp: func(n aip, c context.Context, r aiprov.CompleteReq) (aiprov.CompleteResp, error) {
			resp, err := n.Complete(c, r)
			resp.Text = ""
			return resp, err
		}}, []string{"complete result"}},
	}
}

func aiEmbedMutations() map[string]aiMut {
	calls := 0
	return map[string]aiMut{
		"embed dimension drifts": {&mutAI{emb: func(n aip, c context.Context, m string, in []string) ([][]float32, error) {
			v, err := n.Embed(c, m, in)
			calls++
			if calls%2 == 0 && len(v) > 0 {
				v[0] = v[0][1:]
			}
			return v, err
		}}, []string{"embed shape and stable dimension"}},
		"embed drops a vector": {&mutAI{emb: func(n aip, c context.Context, m string, in []string) ([][]float32, error) {
			v, err := n.Embed(c, m, in)
			if len(v) > 1 {
				v = v[:len(v)-1]
			}
			return v, err
		}}, []string{"embed shape and stable dimension"}},
		"empty embed input accepted": {&mutAI{emb: func(n aip, c context.Context, m string, in []string) ([][]float32, error) {
			fixed := append([]string(nil), in...)
			for i := range fixed {
				if fixed[i] == "" {
					fixed[i] = " "
				}
			}
			return n.Embed(c, m, fixed)
		}}, []string{"embed invalid inputs"}},
		"embed ignores the context": {&mutAI{emb: func(n aip, _ context.Context, m string, in []string) ([][]float32, error) {
			return n.Embed(context.Background(), m, in)
		}}, []string{"cancelled context"}},
		"probe fails": {&mutAI{probe: func() error { return errors.New("down") }}, []string{"provider caps and probe"}},
	}
}

func TestMutationAIProv(t *testing.T) {
	cases := aiCompleteMutations()
	for k, v := range aiEmbedMutations() {
		cases[k] = v
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rr := newRecRunner(t)
			execute[AIProvSubject](rr, func(t T) AIProvSubject {
				f, _ := aiprov.NewFake(8)
				m := *tc.m
				m.aip = f
				return AIProvSubject{Provider: &m}
			}, func(s AIProvSubject) ports.Caps { return s.Provider.Caps() }, aiProvCases())
			rr.mustFail(tc.want...)
		})
	}
}
