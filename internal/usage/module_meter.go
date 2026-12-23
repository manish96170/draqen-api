package usage

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// LimitSource reads one resolved numeric entitlement (entitlements.Resolver satisfies it).
type LimitSource interface {
	Limit(ctx context.Context, ws uuid.UUID, key string) (entitlements.Limit, error)
}

// Deps: every field except Metrics and Resumer is required; an engine that cannot read limits or announce crossings is refused, not silent.
type Deps struct {
	Store     Store
	Crossings Crossings
	Limits    LimitSource
	Clock     clock.Clock
	Metrics   obs.Metrics
	Resumer   RuleResumer // used by Rollover; optional
	Rules     []Rule      // default DefaultRules
	Config    Config
}

// Engine is the buffered usage meter (F25 8.3). Add is lock-sharded and allocation free; Flush writes one batch per call.
type Engine struct {
	d     Deps
	cfg   Config
	buf   *buffer
	reads *readCache
	th    *thresholds
	kick  chan struct{}
	stop  chan struct{}

	flushMu sync.Mutex
	// own is the ownership switch of a flush: the store write, the cache clear and the removal of the cells from flight (or their restore)
	// happen under its write side, and Read holds the read side across {stored total, buffer}, so a reader sees (old store, cells in flight)
	// or (new store, none), never the new store plus the same cells. Add never takes it.
	own      sync.RWMutex
	hook     func(stage string) // test seam: called inside the flush ownership switch
	readHook func(stage string) // test seam: called by Read before it takes the ownership lock ("enter") and once it holds it ("validated")
	wg       sync.WaitGroup
	once     sync.Once
	stopOnce sync.Once
	closed   atomic.Bool
}

var _ Meter = (*Engine)(nil)

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}

func New(d Deps) (*Engine, error) {
	if isNil(d.Store) || isNil(d.Crossings) || isNil(d.Limits) || isNil(d.Clock) {
		return nil, errors.New("usage: Store, Crossings, Limits and Clock are required")
	}
	if d.Rules == nil {
		d.Rules = DefaultRules
	}
	cfg := d.Config.withDefaults()
	e := &Engine{d: d, cfg: cfg, buf: newBuffer(cfg.MaxKeys, cfg.FlushAt), reads: newReadCache(cfg.MaxKeys, cfg.ReadTTL),
		kick: make(chan struct{}, 1), stop: make(chan struct{})}
	e.th = newThresholds(e)
	return e, nil
}

// Dropped counts increments refused: invalid metric, kind or value, or a full buffer.
func (e *Engine) Dropped() int64 { return e.buf.dropped.Load() }

func (e *Engine) key(ws uuid.UUID, metric, dim string, gauge bool) (cellKey, bool) {
	kind, ok := metricKinds[metric]
	if ws == uuid.Nil || !ok || kind != gauge || !validDim(dim) {
		return cellKey{}, false
	}
	return cellKey{ws: ws, metric: metric, dim: dim, period: periodOf(e.d.Clock.Now())}, true
}

// Add never blocks and does no I/O; an invalid or non-positive increment is counted as dropped.
func (e *Engine) Add(ws uuid.UUID, metric, dim string, n int64) {
	k, ok := e.key(ws, metric, dim, false)
	if !ok || n <= 0 || e.closed.Load() || exactMetrics[metric] {
		e.buf.dropped.Add(1)
		return
	}
	if e.buf.add(k, n) {
		select {
		case e.kick <- struct{}{}:
		default:
		}
	}
}

func (e *Engine) count(ctx context.Context, name string, v float64) {
	if !isNil(e.d.Metrics) {
		e.d.Metrics.Count(ctx, name, v, obs.Dim{Key: "area", Value: "usage"})
	}
}

func monthStart(t time.Time) time.Time {
	y, m, _ := t.UTC().Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
}
