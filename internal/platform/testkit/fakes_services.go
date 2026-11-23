package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Entitlements grants the keys in Keys; an unlisted key is false (fail closed).
type Entitlements struct{ Keys map[string]bool }

func (e *Entitlements) Has(_ context.Context, _ uuid.UUID, k string) bool { return e.Keys[k] }

func (e *Entitlements) Limit(context.Context, uuid.UUID, string) (int64, bool) { return 0, false }

func (e *Entitlements) Check(_ context.Context, _ uuid.UUID, k string) error {
	if e.Keys[k] {
		return nil
	}
	return &apperr.Error{Code: apperr.CodeEntitlementRequired, Status: apperr.EntitlementStatusDefault, Extensions: map[string]any{"feature": k}}
}

func (e *Entitlements) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return nil }

func (e *Entitlements) Enum(context.Context, uuid.UUID, string) (string, bool) { return "", false }

func (e *Entitlements) Invalidate(uuid.UUID) {}

type usageKey struct {
	ws     uuid.UUID
	metric string
	dim    string
}

// Usage keeps counters in memory per (workspace, metric, dimension).
type Usage struct {
	mu sync.Mutex
	m  map[usageKey]int64
}

func (u *Usage) Add(_ context.Context, ws uuid.UUID, metric, dim string, n int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.m == nil {
		u.m = map[usageKey]int64{}
	}
	u.m[usageKey{ws, metric, dim}] += n
}

func (u *Usage) Gauge(_ context.Context, ws uuid.UUID, metric string, v int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.m == nil {
		u.m = map[usageKey]int64{}
	}
	u.m[usageKey{ws, metric, ""}] = v
}

func (u *Usage) Used(_ context.Context, ws uuid.UUID, metric, dim string) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.m[usageKey{ws, metric, dim}]
}

func (u *Usage) Flush(context.Context) error { return nil }

// Flags returns the configured flag values.
type Flags struct{ On map[string]bool }

func (f *Flags) Enabled(_ context.Context, k string) bool { return f.On[k] }

func (f *Flags) Variant(context.Context, string, any) (bool, error) { return false, nil }

// Metrics discards everything.
type Metrics struct{}

func (Metrics) Count(context.Context, string, float64, ...obs.Dim) {}

func (Metrics) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
