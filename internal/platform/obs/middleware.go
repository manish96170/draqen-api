package obs

import (
	"net/http"
	"regexp"

	"go.opentelemetry.io/otel/propagation"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// RequestIDHeader carries the request id in and out.
const RequestIDHeader = "X-Request-Id"

var reRequestID = regexp.MustCompile(`^[A-Za-z0-9_.\-]{8,64}$`)

// Middleware is the request-context plumbing of F27 12.2/12.6, not an access log (access logs belong to U18/U19 and the HTTP API at
// Standard). It makes sure ctx has a reqctx.Meta with a request id and a cost accumulator (a valid inbound X-Request-Id is kept, else a
// new id is made), echoes the id in the response, and passes W3C traceparent through so the logger writes trace_id when one is present.
// No span is created here, at any level.
func (o *Obs) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		m := *reqctx.MetaFrom(ctx)
		if m.Cost == nil {
			m.Cost = new(reqctx.Cost)
		}
		if m.RequestID == "" {
			m.RequestID = r.Header.Get(RequestIDHeader)
			if !reRequestID.MatchString(m.RequestID) {
				m.RequestID = ids.New().String()
			}
		}
		if o.cfg.Clock != nil {
			m.Clock = o.cfg.Clock
		}
		w.Header().Set(RequestIDHeader, m.RequestID)
		next.ServeHTTP(w, r.WithContext(reqctx.WithMeta(ctx, &m)))
	})
}
