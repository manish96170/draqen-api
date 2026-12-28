package health

//authz:public public operational endpoint (x-auth public, RULE-7); returns no tenant data

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ReadyTimeout is the budget of the readiness probe (RULE-6).
const ReadyTimeout = 2 * time.Second

// readyTTL coalesces probes: concurrent requests share one round trip and a result is reused for this long, so probe traffic cannot load the database.
const readyTTL = time.Second

// Ready is getHealthReady: one database round trip within ReadyTimeout, else 503 service_unavailable (no detail, no DSN). A nil prober is
// never ready. now is the clock of the result cache (system clock when nil).
func Ready(p db.Prober, now func() time.Time) router.Handler {
	if now == nil {
		now = clock.System().Now
	}
	var (
		mu   sync.Mutex
		at   time.Time
		last db.Status
		sf   singleflight.Group
	)
	probe := func(ctx context.Context) db.Status {
		mu.Lock()
		if !at.IsZero() && now().Sub(at) < readyTTL {
			st := last
			mu.Unlock()
			return st
		}
		mu.Unlock()
		v, _, _ := sf.Do("ready", func() (any, error) {
			pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ReadyTimeout)
			defer cancel()
			st := p.Probe(pctx)
			if pctx.Err() != nil {
				st.Reachable = false
			}
			mu.Lock()
			last, at = st, now()
			mu.Unlock()
			return st, nil
		})
		return v.(db.Status)
	}
	return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
		if p == nil {
			return nil, apperr.New(apperr.CodeServiceUnavailable, "")
		}
		st := probe(ctx)
		if !st.Reachable {
			return nil, apperr.New(apperr.CodeServiceUnavailable, "")
		}
		return &router.Response{Status: http.StatusOK, Body: map[string]string{"status": "ok", "db_mode": string(st.Mode)}}, nil
	}
}
