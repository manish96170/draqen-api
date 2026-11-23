package router

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const (
	defaultBodyLimit = 1 << 20
	maxFilterBytes   = 8 << 10
)

func bodyLimit(rt *Route) int64 {
	if rt == nil || rt.BodyLimit <= 0 {
		return defaultBodyLimit
	}
	return rt.BodyLimit
}

// bodyCapMW (4) answers 413 validation_failed above the route BodyLimit (Content-Length up front, a counting reader for chunked bodies) and
// rejects a GET filter parameter above 8 KB (use POST /v1/<resource>/query).
func bodyCapMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			limit := bodyLimit(r.Route)
			if r.ContentLength > limit {
				return problemResponse(d, r, bodyTooLarge()), nil
			}
			if r.Method == http.MethodGet && len(r.URL.Query().Get("filter")) > maxFilterBytes {
				e := apperr.Validation(apperr.FieldError{Path: "filter", Code: "filter_too_large", Message: "The filter is too large; use the query endpoint."})
				return problemResponse(d, r, e), nil
			}
			if r.Body != nil && r.Body != http.NoBody {
				r.Body = http.MaxBytesReader(nil, r.Body, limit)
			}
			resp, err := next(ctx, r)
			return settle(d, r, resp, err), nil
		}
	}
}
