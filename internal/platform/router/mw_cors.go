package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const (
	corsMethods = "GET, POST, PUT, PATCH, DELETE"
	corsExpose  = "X-Request-Id, X-RateLimit-Requests-Limit, X-RateLimit-Requests-Remaining, X-RateLimit-Requests-Reset, X-RateLimit-Complexity-Limit, X-RateLimit-Complexity-Remaining, X-RateLimit-Complexity-Reset, X-RateLimit-Endpoint-Requests-Limit, X-RateLimit-Endpoint-Requests-Remaining, X-RateLimit-Endpoint-Requests-Reset, X-RateLimit-Endpoint-Name, X-Complexity, Retry-After, Idempotent-Replay, ETag, Deprecation, Sunset, Link"
)

var corsAllowHeaders = map[string]string{
	"authorization": "Authorization", "content-type": "Content-Type", "idempotency-key": "Idempotency-Key",
	"x-draqen-workspace": "X-Draqen-Workspace", "x-draqen-client": "X-Draqen-Client", "x-request-id": "X-Request-Id", "if-none-match": "If-None-Match",
}

var corsMethodSet = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

func preflightHeaders(r *Request) (string, bool) {
	var out []string
	for _, h := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			canon, ok := corsAllowHeaders[h]
			if !ok {
				return "", false
			}
			out = append(out, canon)
		}
	}
	return strings.Join(out, ", "), true
}

func isPreflight(r *Request) bool {
	return r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != ""
}

func (d Deps) originOK(ctx context.Context, r *Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && d.Origins != nil && d.Origins(ctx, origin, r.Header.Get("X-Draqen-Workspace"))
}

// stripCORS removes every handler-supplied CORS header: only the router decides the policy, and credentials are never allowed.
func stripCORS(resp *Response) {
	resp.Headers = resp.Headers.Clone()
	if resp.Headers == nil {
		resp.Headers = http.Header{}
	}
	for k := range resp.Headers {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			delete(resp.Headers, k)
		}
	}
	if !strings.Contains(strings.ToLower(strings.Join(resp.Headers.Values("Vary"), ",")), "origin") {
		resp.Headers.Add("Vary", "Origin")
	}
}

// corsDecorate applies the policy to the final response of a non-preflight request, so early outcomes (413, filter rejection, recovered
// panic, 404, 405) carry the same headers as handler responses. Preflights are finished by corsMW.
func corsDecorate(ctx context.Context, d Deps, r *Request, resp *Response) {
	if isPreflight(r) {
		return
	}
	stripCORS(resp)
	if d.originOK(ctx, r) {
		resp.header("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		resp.header("Access-Control-Expose-Headers", corsExpose)
	}
}

// corsMW (5) is the strict per-workspace allow-list: Access-Control-Allow-Origin echoes only an allowed origin, Vary: Origin is always set,
// credentials are never allowed, and a preflight is answered here without auth and without the database. Other responses are decorated
// by corsDecorate once the whole chain has produced them.
func corsMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if !isPreflight(r) {
				return next(ctx, r)
			}
			ok := d.originOK(ctx, r)
			var resp *Response
			hdrs, hok := preflightHeaders(r)
			if !ok || !hok || !corsMethodSet[r.Header.Get("Access-Control-Request-Method")] {
				resp = problemResponse(d, r, apperr.New(apperr.CodeForbidden, ""))
			} else {
				resp = &Response{Status: http.StatusNoContent}
			}
			stripCORS(resp)
			if resp.Status == http.StatusNoContent {
				resp.Headers.Set("Access-Control-Allow-Methods", corsMethods)
				resp.Headers.Set("Access-Control-Allow-Headers", hdrs)
				resp.Headers.Set("Access-Control-Max-Age", "600")
				resp.header("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			}
			return resp, nil
		}
	}
}
