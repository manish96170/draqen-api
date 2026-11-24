package entitlements

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

type Engine struct {
	d Deps
	c *cache
}

var _ Service = (*Engine)(nil)

func New(d Deps) (*Engine, error) {
	if isNil(d.Source) || isNil(d.Epochs) || isNil(d.Clock) {
		return nil, errors.New("entitlements: Source, Epochs and Clock are required")
	}
	if d.TTL <= 0 || d.TTL > MaxTTL {
		d.TTL = DefaultTTL
	}
	if d.Jitter == nil {
		d.Jitter = func(ws uuid.UUID) float64 { return float64(ws[15]) / 256 } // no randomness in business code (clocklint)
	}
	return &Engine{d: d, c: newCache(maxEntries)}, nil
}

func (e *Engine) deny(ctx context.Context, reason string) {
	if !isNil(e.d.Metrics) {
		e.d.Metrics.Count(ctx, "entitlement_denied", 1, obs.Dim{Key: "reason", Value: reason})
	}
}

// snapshot returns nil when the workspace cannot be resolved; every caller then denies.
func (e *Engine) snapshot(ctx context.Context, ws uuid.UUID) *compiled {
	if ws == uuid.Nil {
		return nil
	}
	ep, err := e.d.Epochs.Epoch(ctx, ws)
	if err != nil {
		e.deny(ctx, "epoch_error")
		return nil
	}
	now := e.d.Clock.Now()
	if c, ok := e.c.get(ws, ep, now); ok {
		return c
	}
	for range 2 {
		fence := e.c.fenceNow()
		snap, err := e.d.Source.Load(ctx, ws)
		if err != nil {
			e.deny(ctx, "source_error")
			return nil
		}
		c := compile(snap)
		ttl := time.Duration(float64(e.d.TTL) * (0.9 + 0.2*e.d.Jitter(ws)))
		until := now.Add(min(ttl, MaxTTL))
		if !snap.Expires.IsZero() && snap.Expires.Before(until) {
			until = snap.Expires
		}
		e.c.put(ws, c, ep, now, until, fence)
		ep2, err := e.d.Epochs.Epoch(ctx, ws)
		if err == nil && ep2 == ep && e.c.fenceNow() == fence {
			return c
		}
		if err != nil {
			break
		}
		ep = ep2
	}
	e.deny(ctx, "revoked_during_load")
	return nil
}

func (e *Engine) Invalidate(ws uuid.UUID) { e.c.invalidate(ws) }

func (e *Engine) lookup(ctx context.Context, ws uuid.UUID, key string, kinds ...string) (Feature, json.RawMessage, bool) {
	c := e.snapshot(ctx, ws)
	if c == nil {
		return Feature{}, nil, false
	}
	f, raw, known := c.value(key, e.d.Clock.Now())
	if !known {
		e.deny(ctx, "unknown_key")
		return Feature{}, nil, false
	}
	for _, k := range kinds {
		if f.Kind == k {
			return f, raw, raw != nil
		}
	}
	e.deny(ctx, "kind_mismatch")
	return f, nil, false
}

func (e *Engine) Has(ctx context.Context, ws uuid.UUID, key string) bool {
	_, raw, ok := e.lookup(ctx, ws, key, "boolean")
	if !ok {
		return false
	}
	if !asBool(raw) {
		e.deny(ctx, "denied")
		return false
	}
	return true
}

func (e *Engine) Check(ctx context.Context, ws uuid.UUID, key string) error {
	if e.Has(ctx, ws, key) {
		return nil
	}
	return e.required(&RequiredError{Feature: key})
}

func (e *Engine) required(r *RequiredError) error {
	if !isNil(e.d.Errors) {
		if err := e.d.Errors.Required(r); err != nil {
			return err
		}
	}
	return r
}

func (e *Engine) Enum(ctx context.Context, ws uuid.UUID, key string) (string, bool) {
	_, raw, ok := e.lookup(ctx, ws, key, "enum")
	if !ok {
		return "", false
	}
	return asEnum(raw)
}

func (e *Engine) Limit(ctx context.Context, ws uuid.UUID, key string) (int64, bool) {
	_, raw, ok := e.lookup(ctx, ws, key, "limit", "quota")
	if !ok {
		return 0, true
	}
	return asLimit(raw)
}

// CheckLimit denies when current+adding exceeds the limit, or when current or adding is negative or the sum overflows.
func (e *Engine) CheckLimit(ctx context.Context, ws uuid.UUID, key string, current, adding int64) error {
	n, limited := e.Limit(ctx, ws, key)
	if !limited || (current >= 0 && adding >= 0 && current <= math.MaxInt64-adding && current+adding <= n) {
		return nil
	}
	e.deny(ctx, "limit")
	return e.required(&RequiredError{Feature: key, Key: key, Limit: n, Used: current, HasLimit: true})
}
