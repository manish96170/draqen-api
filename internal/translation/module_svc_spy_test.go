package translation_test

import (
	"context"
	"strings"
	"sync"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// spy is a provider that records every request. fn decides the result of one segment; the default prefixes the target.
type spy struct {
	kind     providers.Kind
	local    bool
	xml      bool
	maxChars int
	langs    []string
	detects  string // language Detect returns; "" = unsupported
	fn       func(text string) (string, error)
	block    chan struct{} // when set, Translate waits for it or for the context
	panicOn  string

	mu      sync.Mutex
	reqs    []providers.Request
	maxLive int
	live    int
}

func newSpy(k providers.Kind) *spy { return &spy{kind: k} }

func (s *spy) Kind() providers.Kind { return s.kind }

func (s *spy) Caps() providers.Caps {
	c := providers.Caps{Markup: providers.MarkupPlain, MaxCharsPerReq: 5000, MaxSegsPerReq: 100, LocalOnly: s.local, Detects: s.detects != ""}
	if s.xml {
		c.Markup = providers.MarkupXML
	}
	if s.maxChars > 0 {
		c.MaxCharsPerReq = s.maxChars
	}
	if s.langs != nil {
		c.Langs = func(context.Context) ([]string, error) { return s.langs, nil }
	}
	return c
}

func (s *spy) Translate(ctx context.Context, r providers.Request) (providers.Response, error) {
	s.mu.Lock()
	s.reqs = append(s.reqs, r)
	s.live++
	s.maxLive = max(s.maxLive, s.live)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.live--; s.mu.Unlock() }()
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return providers.Response{}, ctx.Err()
		}
	}
	out := providers.Response{Segments: make([]string, len(r.Segments))}
	for i, t := range r.Segments {
		if s.panicOn != "" && strings.Contains(t, s.panicOn) {
			panic("adapter bug")
		}
		res, err := "["+r.Target+"] "+t, error(nil)
		if s.fn != nil {
			res, err = s.fn(t)
		}
		if err != nil {
			if out.Errs == nil {
				out.Errs = make([]error, len(r.Segments))
			}
			out.Errs[i] = err
			continue
		}
		out.Segments[i] = res
		out.BilledChars += len([]rune(t))
	}
	return out, nil
}

func (s *spy) Detect(context.Context, []string) ([]providers.Detection, error) {
	if s.detects == "" {
		return nil, providers.ErrUnsupported
	}
	return []providers.Detection{{Lang: s.detects, Confidence: 0.9}}, nil
}

func (s *spy) SyncGlossary(context.Context, providers.NativeGlossary) (string, error) {
	return "", providers.ErrUnsupported
}

func (s *spy) Test(context.Context) error { return nil }

// calls is the number of Translate calls; texts every segment seen, in call order.
func (s *spy) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reqs)
}

func (s *spy) texts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.reqs {
		out = append(out, r.Segments...)
	}
	return out
}

func (s *spy) lastSource() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reqs) == 0 {
		return "<none>"
	}
	return s.reqs[len(s.reqs)-1].Source
}
