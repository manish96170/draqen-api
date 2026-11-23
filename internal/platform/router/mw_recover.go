package router

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// recoverMW (1) turns a panic into the generic 500 problem and a metric. The panic value never leaves the process (only its type is logged).
func recoverMW(d Deps) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (resp *Response, err error) {
			defer func() {
				p := recover()
				if p == nil {
					return
				}
				if p == http.ErrAbortHandler {
					panic(p)
				}
				if d.Metrics != nil {
					d.Metrics.Count(ctx, "http.panics", 1)
				}
				d.log().ErrorContext(ctx, "router: panic recovered", "request_id", r.Meta.RequestID,
					"panic_type", fmt.Sprintf("%T", p), "stack", string(debug.Stack()))
				resp, err = problemResponse(d, r, apperr.New(apperr.CodeInternal, "")), nil
			}()
			return next(ctx, r)
		}
	}
}
