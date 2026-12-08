package providers

import (
	"context"
	"errors"
	"time"
)

// ChainConfig bounds the work of one Translate call.
type ChainConfig struct {
	CallTimeout time.Duration // deadline per provider call (RULE: 20 s); 0 = only the caller's deadline
	Retries     int           // extra tries on the same provider after a transient call error
	MaxCalls    int           // retry budget: provider calls across the whole chain, retries included
	Backoff     time.Duration // pause before a retry; 0 = none
}

// DefaultChainConfig is 20 s per call, one retry per provider, at most 6 calls.
func DefaultChainConfig() ChainConfig {
	return ChainConfig{CallTimeout: 20 * time.Second, Retries: 1, MaxCalls: 6, Backoff: 100 * time.Millisecond}
}

// Input is one chain call. Classes is per segment (nil or short = DataStandard).
type Input struct {
	Request
	Classes []DataClass
	Policy  Policy
}

// Skip reasons recorded in Attempt.
const (
	SkipPrivacy = "privacy"
	SkipCircuit = "circuit_open"
	SkipBudget  = "budget"
)

// Attempt is one entry of the call log: a skipped provider (Skip set) or one provider call (Class of its outcome).
// It never carries text.
type Attempt struct {
	Provider string
	Skip     string
	Segments int
	Class    Class
}

// Result holds, per request segment, the text, its error (nil = translated), and the provider that served it.
type Result struct {
	Segments []string
	Errs     []error
	Served   []string
	Billed   map[string]int
	Attempts []Attempt
}

// Chain tries the registered providers in order, falling through on classified errors.
type Chain struct {
	reg *Registry
	cfg ChainConfig
}

// NewChain returns a chain over reg. Zero fields of cfg take the defaults, except Backoff and Retries (0 means none).
func NewChain(reg *Registry, cfg ChainConfig) *Chain {
	if cfg.MaxCalls <= 0 {
		cfg.MaxCalls = DefaultChainConfig().MaxCalls
	}
	return &Chain{reg: reg, cfg: cfg}
}

type run struct {
	in      Input
	res     Result
	pending []int
	calls   int
}

// Translate returns nil only when every segment was translated. Otherwise the Result still holds the segments that
// were: the error is ErrPartial, ErrPrivacyBlocked (nothing was allowed to leave), ErrUnavailable, or the context error.
func (c *Chain) Translate(ctx context.Context, in Input) (Result, error) {
	n := len(in.Segments)
	r := &run{in: in, res: Result{Segments: make([]string, n), Errs: make([]error, n), Served: make([]string, n), Billed: map[string]int{}}}
	for i := 0; i < n; i++ {
		if i < len(in.Classes) && in.Classes[i] == DataForbidden {
			r.res.Errs[i] = ErrPrivacyBlocked
			continue
		}
		r.pending = append(r.pending, i)
	}
	for _, p := range c.reg.List() {
		if len(r.pending) == 0 || ctx.Err() != nil {
			break
		}
		c.tryProvider(ctx, r, p)
	}
	return r.res, r.finish(ctx)
}

func (r *run) finish(ctx context.Context) error {
	if len(r.pending) == 0 {
		for _, e := range r.res.Errs {
			if e != nil {
				return r.verdict()
			}
		}
		return nil
	}
	for _, i := range r.pending {
		if r.res.Errs[i] == nil {
			r.res.Errs[i] = ErrUnavailable
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.verdict()
}

func (r *run) verdict() error {
	ok, blocked := 0, 0
	for _, e := range r.res.Errs {
		switch {
		case e == nil:
			ok++
		case errors.Is(e, ErrPrivacyBlocked):
			blocked++
		}
	}
	switch {
	case ok > 0:
		return ErrPartial
	case blocked == len(r.res.Errs) && blocked > 0:
		return ErrPrivacyBlocked
	}
	return ErrUnavailable
}
