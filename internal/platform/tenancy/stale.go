package tenancy

import (
	"errors"
	"time"
)

// DefaultStaleIfError bounds fail-static serving (multi-company-deployment.md 4.2: 10 min).
const DefaultStaleIfError = 10 * time.Minute

// ErrControlUnavailable is returned when the control plane cannot be read and no placement may be served from the cache. It is never
// ErrUnknownTenant: the caller must answer 503, not 404.
var ErrControlUnavailable = errors.New("tenancy: control plane unavailable")

// serveStale reports whether an expired entry may still be served because the control plane failed. Only an active placement qualifies and
// only up to staleIfError after it was fetched: a tenant that was suspended, moving or failed is never served from a stale copy, and an
// uncached tenant fails closed.
func serveStale(e entry, ok bool, now time.Time, staleIfError time.Duration) bool {
	return ok && e.p.Status == StatusActive && now.Sub(e.fetched) <= staleIfError
}
