package router

import (
	"context"
	"errors"
	"net/http"
)

// Admission is what a RateGate returns from Admit: the headers to put on the response (also on a denial) and the gate's own state, which
// the middleware hands back to Settle untouched.
type Admission struct {
	Header http.Header
	State  any
}

// RateGate is the consumer-side view of the limiter (ratelimit.Gate implements it; router cannot import ratelimit, which imports router).
// Admit returns an error for a denial (apperr ratelimited or cost_exceeded, with Retry) and still returns the headers. Settle runs after
// the handler (and after a denial, so the gate can record it) and returns the headers to add.
type RateGate interface {
	Admit(ctx context.Context, r *Request) (Admission, error)
	Settle(ctx context.Context, r *Request, a Admission, status int) http.Header
}

// RateLimitMW (8 and 13) admits a request before the handler (requests bucket, declared cost, endpoint limit) and settles after it,
// adding X-RateLimit-* and X-Complexity to every response, a denial included. Routes with auth "signed" keep their own limiter. A nil or
// typed-nil gate is a boot error. It sits after tenancy in Deps.Middleware and does not touch Chain.
func RateLimitMW(d Deps, g RateGate) (Middleware, error) {
	if isNil(g) {
		return nil, errors.New("router: RateLimitMW needs a RateGate")
	}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if r.Route == nil || r.Route.Auth == "signed" {
				return next(ctx, r)
			}
			ctx = context.WithValue(ctx, rateKey{}, true)
			adm, err := g.Admit(ctx, r)
			var resp *Response
			if err != nil {
				resp = problemResponse(d, r, err)
			} else {
				h, herr := next(ctx, r)
				resp = settle(d, r, h, herr)
			}
			return withHeaders(resp, adm.Header, g.Settle(ctx, r, adm, resp.Status)), nil
		}
	}, nil
}

// withHeaders returns a copy of resp with the gate headers set; the handler's own headers are kept except the ones the gate owns.
func withHeaders(resp *Response, hs ...http.Header) *Response {
	c := *resp
	c.Headers = resp.Headers.Clone()
	if c.Headers == nil {
		c.Headers = http.Header{}
	}
	for _, h := range hs {
		for k, v := range h {
			c.Headers[k] = v
		}
	}
	return &c
}
