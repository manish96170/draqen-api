package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const maxRequestIDLen = 64

func validRequestID(s string) bool {
	if s == "" || len(s) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// requestIDMW (2) accepts a client X-Request-Id of up to 64 characters of [A-Za-z0-9_.-] and generates a UUIDv7 otherwise.
func requestIDMW(Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			id := r.Header.Get("X-Request-Id")
			if !validRequestID(id) {
				id = ids.New().String()
			}
			r.Meta.RequestID = id
			resp, err := next(ctx, r)
			if resp != nil {
				resp.header("X-Request-Id", id)
			}
			return resp, err
		}
	}
}

var origins = map[string]bool{"ui": true, "api": true, "mcp": true, "cli": true}

// newMeta builds the request meta. The origin comes from the prefix of X-Draqen-Client (default api); the IP is the transport peer,
// forwarding headers are the adapter's business (U15).
func newMeta(r *http.Request, c clock.Clock) *reqctx.Meta {
	if c == nil {
		c = clock.System()
	}
	client := r.Header.Get("X-Draqen-Client")
	kind, _, _ := strings.Cut(strings.ToLower(client), "/")
	if !origins[kind] {
		kind = "api"
	}
	if len(client) > 64 {
		client = client[:64]
	}
	ip := r.RemoteAddr
	if i := strings.LastIndexByte(ip, ':'); i > 0 {
		ip = strings.Trim(ip[:i], "[]")
	}
	ua := r.UserAgent()
	if len(ua) > 256 {
		ua = ua[:256]
	}
	return &reqctx.Meta{ChainID: ids.New(), Origin: reqctx.Origin{Type: kind, Client: client}, IP: ip, UserAgent: ua, Clock: c, Cost: new(reqctx.Cost)}
}
