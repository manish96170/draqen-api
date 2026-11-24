package ratelimit

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"
)

type usageKey struct {
	ws        uuid.UUID
	hour      time.Time
	kind      string
	cred      uuid.UUID
	endpoint  string
	quotaUser uuid.UUID
}

// UsageEvent is one finished request for api_usage_hourly (06 13.10). Anonymous and first-party UI traffic is not itemised: the caller
// skips them, and a row without a workspace is dropped (the table is tenant-owned).
type UsageEvent struct {
	Workspace, CredID, UserID uuid.UUID
	CredKind, Endpoint        string
	Cost                      float64
	Status                    int
}

// Record adds one api_usage_hourly increment in memory; a full buffer drops the row and counts it.
func (e *Engine) Record(ev UsageEvent) {
	if ev.Workspace == uuid.Nil {
		return
	}
	hour := e.clk.Now().Truncate(time.Hour)
	k := usageKey{ev.Workspace, hour, ev.CredKind, ev.CredID, ev.Endpoint, ev.UserID}
	cost := int64(0)
	if c := math.Round(ev.Cost); c > 0 && !math.IsInf(c, 0) {
		cost = int64(math.Min(c, MaxRequestCost))
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.usage[k]
	if !ok {
		if len(e.usage) >= e.cfg.MaxUsageRows {
			e.dropped.Add(1)
			e.count(context.Background(), "ratelimit.usage_dropped")
			return
		}
		r = &UsageRow{Workspace: ev.Workspace, Hour: hour, CredKind: ev.CredKind, CredID: ev.CredID, UserID: ev.UserID, Endpoint: ev.Endpoint}
		e.usage[k] = r
	}
	r.Requests = satAdd(r.Requests, 1)
	r.Cost = satAdd(r.Cost, cost)
	r.MaxCost = max(r.MaxCost, cost)
	if ev.Status == 429 {
		r.Throttled = satAdd(r.Throttled, 1)
	}
	if ev.Status >= 500 {
		r.Errors = satAdd(r.Errors, 1)
	}
}

// satAdd adds without wrapping: a total that would overflow stays at the maximum (usage is a report, never a gate).
func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}
