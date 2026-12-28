package health

//authz:public public operational endpoint (x-auth public, RULE-7); returns no tenant data

import (
	"context"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ReadyTimeout is the budget of the readiness probe (RULE-6).
const ReadyTimeout = 2 * time.Second

// Ready is getHealthReady: one database round trip within ReadyTimeout, else 503 service_unavailable (no detail, no DSN). A nil prober is
// never ready.
func Ready(p db.Prober) router.Handler {
	return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
		if p == nil {
			return nil, apperr.New(apperr.CodeServiceUnavailable, "")
		}
		pctx, cancel := context.WithTimeout(ctx, ReadyTimeout)
		defer cancel()
		st := p.Probe(pctx)
		if !st.Reachable || pctx.Err() != nil {
			return nil, apperr.New(apperr.CodeServiceUnavailable, "")
		}
		return &router.Response{Status: http.StatusOK, Body: map[string]string{"status": "ok", "db_mode": string(st.Mode)}}, nil
	}
}
