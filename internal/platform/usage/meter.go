package usage

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Ticker is the time trigger; tests drive it by hand.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

type realTicker struct{ *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.Ticker.C }

// Deps: Sink, Clock, Limits and Notify are required (a meter that cannot read limits or announce crossings is refused, not silent).
type Deps struct {
	Sink       Sink
	Clock      clock.Clock
	Limits     entitlements.Service
	Notify     Notifier
	Rules      []Rule // default DefaultRules
	Metrics    obs.Metrics
	NewTicker  func(time.Duration) Ticker
	FlushEvery time.Duration // default 5 s
	FlushAt    int           // default 200 increments
	MaxKeys    int           // default 10000 buffered cells
	ReadTTL    time.Duration // default 30 s
}

type Buffered struct {
	d       Deps
	buf     *buffer
	reads   *readCache
	th      *thresholds
	flushMu sync.Mutex
	kick    chan struct{}
	stop    chan struct{}
	wg      sync.WaitGroup
	once    sync.Once
}

var _ Meter = (*Buffered)(nil)

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}

func New(d Deps) (*Buffered, error) {
	if isNil(d.Sink) || isNil(d.Clock) || isNil(d.Limits) || isNil(d.Notify) {
		return nil, errors.New("usage: Sink, Clock, Limits and Notify are required")
	}
	if d.FlushEvery <= 0 {
		d.FlushEvery = 5 * time.Second
	}
	if d.FlushAt <= 0 {
		d.FlushAt = 200
	}
	if d.MaxKeys <= 0 {
		d.MaxKeys = 10000
	}
	if d.ReadTTL <= 0 {
		d.ReadTTL = 30 * time.Second
	}
	if d.NewTicker == nil {
		d.NewTicker = func(x time.Duration) Ticker { return realTicker{time.NewTicker(x)} }
	}
	if d.Rules == nil {
		d.Rules = DefaultRules
	}
	m := &Buffered{d: d, buf: newBuffer(d.MaxKeys, d.FlushAt), reads: newReadCache(d.MaxKeys, d.ReadTTL),
		kick: make(chan struct{}, 1), stop: make(chan struct{})}
	m.th = newThresholds(m)
	return m, nil
}

// Dropped counts increments refused: invalid metric, kind or value, or a full buffer.
func (m *Buffered) Dropped() int64 { return m.buf.dropped.Load() }

func (m *Buffered) key(ws uuid.UUID, metric, dim string, gauge bool) (cellKey, bool) {
	kind, ok := metricKinds[metric]
	if ws == uuid.Nil || !ok || kind != gauge || len(dim) > 200 || !utf8.ValidString(dim) {
		return cellKey{}, false
	}
	n := m.d.Clock.Now().UTC()
	return cellKey{ws, metric, time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC), dim}, true
}

// Add never blocks and does no I/O; an invalid or non-positive increment is counted as dropped.
func (m *Buffered) Add(_ context.Context, ws uuid.UUID, metric, dim string, n int64) {
	k, ok := m.key(ws, metric, dim, false)
	if !ok || n <= 0 {
		m.buf.dropped.Add(1)
		return
	}
	m.stage(k, n, false)
}

func (m *Buffered) Gauge(_ context.Context, ws uuid.UUID, metric string, v int64) {
	k, ok := m.key(ws, metric, "", true)
	if !ok || v < 0 {
		m.buf.dropped.Add(1)
		return
	}
	m.stage(k, v, true)
}

func (m *Buffered) stage(k cellKey, n int64, gauge bool) {
	if m.buf.add(k, n, gauge) {
		select {
		case m.kick <- struct{}{}:
		default:
		}
	}
}

// Used is the cached stored total (30 s, dropped on every flush) plus the unflushed buffer. On a read error the last cached value
// is used when there is one; otherwise only the local buffer counts (documented soft overshoot, 06 13.7).
func (m *Buffered) Used(ctx context.Context, ws uuid.UUID, metric, dim string) int64 {
	k, ok := m.key(ws, metric, dim, metricKinds[metric])
	if !ok {
		return 0
	}
	base := m.reads.get(ctx, k, m.d.Clock.Now(), func() (int64, error) {
		return m.d.Sink.Total(ctx, ws, k.period, metric, dim)
	})
	if v, gauge, found := m.buf.read(k); found {
		if gauge {
			return v
		}
		return satAdd(base, v)
	}
	return base
}
