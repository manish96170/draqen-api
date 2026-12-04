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
	// overflow gates hosts that found no free slot; see note.
	overflow time.Time
}

func newRetryGate(c clock.Clock) *retryGate { return &retryGate{clk: c, until: map[string]time.Time{}} }

func (g *retryGate) check(host string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clk.Now()
	if u, ok := g.until[host]; ok {
		if now.Before(u) {
			return &RetryAfterError{Until: u}
		}
		delete(g.until, host)
	}
	if _, known := g.until[host]; !known && now.Before(g.overflow) {
		return &RetryAfterError{Until: g.overflow}
	}
	return nil
}

// note records a Retry-After. A live gate is never evicted: when all slots hold live gates, a further host is covered by
// one shared overflow gate that blocks every host without a slot of its own until it ends (fail closed, bounded).
func (g *retryGate) note(host string, status int, h http.Header) {
	if !retryStatus(status) {
		return
	}
	now := g.clk.Now()
	d, ok := parseRetryAfter(h.Get("Retry-After"), now)
	if !ok || d == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	u := now.Add(d)
	if _, known := g.until[host]; !known && len(g.until) >= maxGateHosts {
		g.purge(now)
	}
	if _, known := g.until[host]; !known && len(g.until) >= maxGateHosts {
		if u.After(g.overflow) {
			g.overflow = u
		}
		return
	}
	if u.After(g.until[host]) {
		g.until[host] = u
	}
}

func (g *retryGate) purge(now time.Time) {
	for h, u := range g.until {
		if !now.Before(u) {
			delete(g.until, h)
		}
	}
}

// parseRetryAfter reads delta-seconds or an HTTP date and caps the result at MaxRetryAfter.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if digits(v) {
		s, err := strconv.ParseUint(v, 10, 63)
		if err != nil || s > uint64(MaxRetryAfter/time.Second) {
			return MaxRetryAfter, true // any syntactically valid number, however large, saturates at the cap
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

func digits(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return v != ""
}

// retryStatus: the statuses whose Retry-After is honoured. A redirect carrying one is not followed before it elapses.
func retryStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusMovedPermanently, http.StatusFound,
		http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}
