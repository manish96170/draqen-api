package safehttp

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const (
	// MaxRetryAfter caps what a remote can make us wait.
	MaxRetryAfter = time.Hour
	maxGateHosts  = 256
)

// retryGate refuses calls to a host until its Retry-After (on 429 or 503) has passed; the call at the exact
// boundary instant is allowed.
type retryGate struct {
	mu    sync.Mutex
	clk   clock.Clock
	until map[string]time.Time
}

func newRetryGate(c clock.Clock) *retryGate { return &retryGate{clk: c, until: map[string]time.Time{}} }

func (g *retryGate) check(host string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	u, ok := g.until[host]
	if !ok {
		return nil
	}
	if g.clk.Now().Before(u) {
		return &RetryAfterError{Until: u}
	}
	delete(g.until, host)
	return nil
}

func (g *retryGate) note(host string, status int, h http.Header) {
	if status != http.StatusTooManyRequests && status != http.StatusServiceUnavailable {
		return
	}
	now := g.clk.Now()
	d, ok := parseRetryAfter(h.Get("Retry-After"), now)
	if !ok || d == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.until) >= maxGateHosts {
		g.evict(now)
	}
	if u := now.Add(d); u.After(g.until[host]) {
		g.until[host] = u
	}
}

func (g *retryGate) evict(now time.Time) {
	var oldest string
	for h, u := range g.until {
		if !now.Before(u) {
			delete(g.until, h)
		} else if oldest == "" || u.Before(g.until[oldest]) {
			oldest = h
		}
	}
	if len(g.until) >= maxGateHosts {
		delete(g.until, oldest)
	}
}

// parseRetryAfter reads delta-seconds or an HTTP date and caps the result at MaxRetryAfter.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if s, err := strconv.ParseUint(v, 10, 63); err == nil {
		if s > uint64(MaxRetryAfter/time.Second) {
			return MaxRetryAfter, true
		}
		return time.Duration(s) * time.Second, true
	}
	t, err := http.ParseTime(v)
	if err != nil {
		return 0, false
	}
	d := t.Sub(now)
	return max(0, min(d, MaxRetryAfter)), true
}
