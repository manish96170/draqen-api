package router

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const (
	defaultBodyLimit = 1 << 20
	maxFilterBytes   = 8 << 10
	maxBufferedBody  = 4 << 20
)

func bodyLimit(rt *Route) int64 {
	if rt == nil || rt.BodyLimit <= 0 {
		return defaultBodyLimit
	}
	return rt.BodyLimit
}

// bodyCapMW (4) answers 413 validation_failed above the route BodyLimit (Content-Length up front, a counting reader for chunked bodies) and
// buffers an unknown-length body up to the limit (4 MiB) so an oversized one is refused before any handler runs, and rejects a GET filter parameter above 8 KB (use POST /v1/<resource>/query).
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
				if r.ContentLength < 0 && limit <= maxBufferedBody {
					b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
					switch {
					case err != nil:
						return problemResponse(d, r, invalid("", "invalid_body", "The request body could not be read.")), nil
					case int64(len(b)) > limit:
						return problemResponse(d, r, bodyTooLarge()), nil
					}
					r.Body = io.NopCloser(bytes.NewReader(b))
				} else {
					r.Body = http.MaxBytesReader(nil, r.Body, limit)
				}
			}
			resp, err := next(ctx, r)
			return settle(d, r, resp, err), nil
		}
	}
}
