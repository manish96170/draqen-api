package ratelimit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Engine is the tiered limiter (F19 8.4, R2-X6): authenticated traffic is admitted against an in-container view of each leaky bucket
// (the lease), whose deltas are merged into the persisted bucket by Flush (every FlushEvery or FlushAfter admits) for API-key and OAuth
// subjects only; unauthenticated IP and first-party UI buckets stay local because the edge limits cover them. The request path never
// touches the Store. Accuracy bound between instances: instances x FlushAfter admits. Engine implements Limiter.
type Engine struct {
	cfg  Config
	clk  clock.Clock
	oc   ovCache
	kick chan struct{}

	flushMu sync.Mutex
	mu      sync.Mutex
	buckets map[string]*bucket
	usage   map[usageKey]*UsageRow
	since   int
	failAt  time.Time // first failed flush of the current outage; zero while healthy

	dropped atomic.Int64
	stop    chan struct{}
	done    chan struct{}
}

var _ Limiter = (*Engine)(nil)

func New(c Config) (*Engine, error) {
	if c.Store == nil {
		return nil, errors.New("ratelimit: Config needs a Store")
	}
	c = c.withDefaults()
	return &Engine{cfg: c, clk: c.Clock, kick: make(chan struct{}, 1), buckets: map[string]*bucket{}, usage: map[usageKey]*UsageRow{},
		oc: ovCache{m: map[string]cached{}, gen: map[uuid.UUID]uint64{}}}, nil
}

// Dropped counts usage rows dropped because the buffer was full (also the metric ratelimit.usage_dropped).
func (e *Engine) Dropped() int64 { return e.dropped.Load() }

func (e *Engine) count(ctx context.Context, name string, dims ...obs.Dim) {
	if e.cfg.Metrics != nil {
		e.cfg.Metrics.Count(ctx, name, 1, dims...)
	}
}

func persistedKind(k SubjectKind) bool {
	return k == "user" || k == "app_user" || k == "oauth_app" || k == KindAggregate
}

// getLocked returns the local bucket, creating it; nil means the table is full and the caller must deny. Idle buckets are purged first.
func (e *Engine) getLocked(k BucketKey, capacity float64, now time.Time) *bucket {
	lk := k.local()
	if b, ok := e.buckets[lk]; ok {
		return b
	}
	if len(e.buckets) >= e.cfg.MaxBuckets {
		for key, b := range e.buckets {
			if !b.persisted && b.leaked(now, b.cap) == 0 {
				delete(e.buckets, key)
			}
		}
		if len(e.buckets) >= e.cfg.MaxBuckets {
			return nil
		}
	}
	b := &bucket{key: k, at: now, cap: capacity, persisted: persistedKind(k.Kind)}
	e.buckets[lk] = b
	return b
}

// Start runs the flush loop until Close. Safe to omit in tests, which call Flush directly.
func (e *Engine) Start() {
	e.stop, e.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(e.done)
		t := time.NewTicker(e.cfg.FlushEvery)
		defer t.Stop()
		for {
			select {
			case <-e.stop:
				return
			case <-t.C:
			case <-e.kick:
			}
			_ = e.Flush(context.Background())
		}
	}()
}

// Close stops the loop and flushes once (shutdown and the end of a Lambda invocation).
func (e *Engine) Close(ctx context.Context) error {
	if e.stop != nil {
		close(e.stop)
		<-e.done
		e.stop = nil
	}
	return e.Flush(ctx)
}
