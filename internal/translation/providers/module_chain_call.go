package providers

import (
	"context"
	"fmt"
	"time"
)

func (c *Chain) tryProvider(ctx context.Context, r *run, p Provider) {
	ok, blocked := r.in.Policy.Filter(r.pending, r.in.Classes, p.Local())
	for _, b := range blocked {
		if r.res.Errs[b.Index] == nil {
			r.res.Errs[b.Index] = ErrPrivacyBlocked
		}
	}
	if len(ok) == 0 {
		r.res.Attempts = append(r.res.Attempts, Attempt{Provider: p.Name, Skip: SkipPrivacy})
		return
	}
	var resp Response
	var cls Class
	var err error
	for try := 0; ; try++ {
		if r.calls >= c.cfg.MaxCalls {
			r.res.Attempts = append(r.res.Attempts, Attempt{Provider: p.Name, Skip: SkipBudget})
			return
		}
		tk, aerr := p.Breaker.Allow()
		if aerr != nil {
			r.res.Attempts = append(r.res.Attempts, Attempt{Provider: p.Name, Skip: SkipCircuit})
			return
		}
		r.calls++
		resp, err = c.call(ctx, p, r.in.Request, ok)
		cls = callClass(ctx, resp, err)
		p.Breaker.Done(tk, cls)
		r.res.Attempts = append(r.res.Attempts, Attempt{Provider: p.Name, Segments: len(ok), Class: cls})
		if !cls.Retryable() || try >= c.cfg.Retries || ctx.Err() != nil || !pause(ctx, c.cfg.Backoff) {
			break
		}
	}
	r.apply(p.Name, ok, resp, err, cls)
}

func (c *Chain) call(ctx context.Context, p Provider, base Request, idx []int) (Response, error) {
	req := base
	req.Segments = make([]string, len(idx))
	for j, i := range idx {
		req.Segments[j] = base.Segments[i]
	}
	if c.cfg.CallTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.cfg.CallTimeout)
		defer cancel()
	}
	resp, err := p.T.Translate(ctx, req)
	if err == nil && (len(resp.Segments) != len(idx) || (resp.Errs != nil && len(resp.Errs) != len(idx))) {
		err = fmt.Errorf("%w: %w", ErrTransient, ErrBadResponse)
	}
	return resp, err
}

// callClass is the class that counts for the breaker: a caller cancel is neutral, a call is a success when any
// segment succeeded, else the class of the first segment error.
func callClass(ctx context.Context, resp Response, err error) Class {
	if err != nil {
		if ctx.Err() != nil {
			return ClassCanceled
		}
		if c := Classify(err); c != ClassCanceled {
			return c
		}
		return ClassTransient
	}
	first := ClassNone
	for _, e := range resp.Errs {
		if e == nil {
			return ClassNone
		}
		if first == ClassNone {
			first = Classify(e)
		}
	}
	return first
}

func (r *run) apply(name string, idx []int, resp Response, err error, cls Class) {
	left := r.pending[:0:0]
	served := map[int]bool{}
	if err == nil {
		for j, i := range idx {
			if resp.Errs != nil && resp.Errs[j] != nil {
				r.res.Errs[i] = resp.Errs[j]
				continue
			}
			r.res.Segments[i], r.res.Errs[i], r.res.Served[i] = resp.Segments[j], nil, name
			served[i] = true
		}
		if len(served) > 0 {
			r.res.Billed[name] += resp.BilledChars
		}
	} else if cls != ClassCanceled {
		for _, i := range idx {
			r.res.Errs[i] = err
		}
	}
	for _, i := range r.pending {
		if !served[i] {
			left = append(left, i)
		}
	}
	r.pending = left
}

func pause(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
