package flags

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Flag is one feature_flags row (06 17.1). Workspace is uuid.Nil for the instance-wide default. ExpiresAt is informational:
// an expired flag keeps evaluating to its last value and flaglint reports it.
type Flag struct {
	Key       string
	Workspace uuid.UUID
	Enabled   bool
	Rollout   int
	Payload   json.RawMessage
	ExpiresAt *time.Time
}

// Source returns the effective rows of ws under the RLS of the feature_flags table: the instance rows and the rows of ws (all instance rows
// when ws is uuid.Nil). A source may return only the winning row per key (a workspace row replaces the instance row, as the Engine
// resolves it); the Engine accepts both shapes.
type Source interface {
	Load(ctx context.Context, ws uuid.UUID) ([]Flag, error)
}

type Deps struct {
	Source  Source
	Clock   clock.Clock
	Metrics obs.Metrics
	TTL     time.Duration // default and cap 30 s
}

type entry struct {
	rows  map[string][]Flag
	until time.Time
}

type Engine struct {
	d     Deps
	mu    sync.Mutex
	m     map[uuid.UUID]entry
	fence uint64
}

var _ Service = (*Engine)(nil)

const maxEntries = 1000

func New(d Deps) (*Engine, error) {
	for _, v := range []any{d.Source, d.Clock} {
		if v == nil || (reflect.ValueOf(v).Kind() == reflect.Pointer && reflect.ValueOf(v).IsNil()) {
			return nil, errors.New("flags: Source and Clock are required")
		}
	}
	if d.TTL <= 0 || d.TTL > 30*time.Second {
		d.TTL = 30 * time.Second
	}
	return &Engine{d: d, m: map[uuid.UUID]entry{}}, nil
}

// Invalidate drops the cached rows of ws (uuid.Nil drops everything); a load in flight cannot publish afterwards.
func (e *Engine) Invalidate(ws uuid.UUID) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fence++
	if ws == uuid.Nil {
		e.m = map[uuid.UUID]entry{}
	}
	delete(e.m, ws)
}

func (e *Engine) rows(ctx context.Context, ws uuid.UUID) (map[string][]Flag, error) {
	now := e.d.Clock.Now()
	e.mu.Lock()
	c, ok := e.m[ws]
	fence := e.fence
	e.mu.Unlock()
	if ok && now.Before(c.until) {
		return c.rows, nil
	}
	list, err := e.d.Source.Load(ctx, ws)
	if err != nil {
		return nil, err
	}
	by := map[string][]Flag{}
	for _, f := range list {
		by[f.Key] = append(by[f.Key], f)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if fence == e.fence {
		if len(e.m) >= maxEntries {
			e.m = map[uuid.UUID]entry{}
		}
		e.m[ws] = entry{by, now.Add(e.d.TTL)}
	}
	return by, nil
}

func (e *Engine) count(ctx context.Context, result string) {
	if e.d.Metrics != nil {
		e.d.Metrics.Count(ctx, "flag_evaluations", 1, obs.Dim{Key: "result", Value: result})
	}
}

// Enabled: unknown flag, load error, duplicate rows and an invalid rollout are all false. A workspace row replaces the instance row.
func (e *Engine) Enabled(ctx context.Context, key string) bool {
	_, on, _ := e.eval(ctx, key)
	e.count(ctx, map[bool]string{true: "on", false: "off"}[on])
	return on
}
