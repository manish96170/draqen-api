package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const (
	corsMethods = "GET, POST, PUT, PATCH, DELETE"
	corsExpose  = "X-Request-Id, X-RateLimit-Limit, X-RateLimit-Remaining, X-RateLimit-Reset, X-Complexity, Retry-After, Idempotent-Replay, ETag, Deprecation, Sunset, Link"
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

// corsMW (5) is the strict per-workspace allow-list: Access-Control-Allow-Origin echoes only an allowed origin, Vary: Origin is always set,
// credentials are never allowed, and a preflight is answered here without auth and without the database.
func corsMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			origin := r.Header.Get("Origin")
			ok := origin != "" && d.Origins != nil && d.Origins(ctx, origin, r.Header.Get("X-Draqen-Workspace"))
			preflight := r.Method == http.MethodOptions && origin != "" && r.Header.Get("Access-Control-Request-Method") != ""
			var resp *Response
			if preflight {
				hdrs, hok := preflightHeaders(r)
				if !ok || !hok || !corsMethodSet[r.Header.Get("Access-Control-Request-Method")] {
					resp = problemResponse(d, r, apperr.New(apperr.CodeForbidden, ""))
				} else {
					resp = &Response{Status: http.StatusNoContent, Headers: http.Header{"Access-Control-Allow-Methods": {corsMethods},
						"Access-Control-Allow-Headers": {hdrs}, "Access-Control-Max-Age": {"600"}}}
				}
			} else {
				var err error
				resp, err = next(ctx, r)
				resp = settle(d, r, resp, err)
			}
			resp.Headers = resp.Headers.Clone()
			if resp.Headers == nil {
				resp.Headers = http.Header{}
			}
			resp.Headers.Add("Vary", "Origin")
			if ok && (!preflight || resp.Status == http.StatusNoContent) {
				resp.header("Access-Control-Allow-Origin", origin)
				if !preflight {
					resp.header("Access-Control-Expose-Headers", corsExpose)
				}
			}
			return resp, nil
		}
	}
}
