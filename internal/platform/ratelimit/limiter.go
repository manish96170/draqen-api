package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Engine is the tiered limiter (F19 8.4, R2-X6): authenticated traffic is admitted against an in-container view of each leaky bucket
// (the lease), whose deltas are merged into the persisted bucket by Flush (every FlushEvery or FlushAfter admits) for API-key and OAuth
// subjects only; unauthenticated IP and first-party UI buckets stay local because the edge limits cover them. A persisted bucket is read
// from the Store once, on first use in this instance (lease acquisition, a bounded call); after that the request path never touches the
// Store. Accuracy bound between instances: instances x FlushAfter admits. Engine implements Limiter.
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
	failAt  time.Time               // first failed store call of the current outage; zero while healthy
	retry   *batch                  // the flush attempt the store has not acknowledged; resent with the same id (M04)
	txOnly  bool                    // the Store works only inside a request transaction (TxStore): flushes go through Attach (flush_tx.go)
	txb     map[uuid.UUID]*batch    // per workspace, the batch of a TxStore that no committed transaction has acknowledged
	txLast  map[uuid.UUID]time.Time // per workspace, the last time a batch was taken
	lost    atomic.Int64
	loading time.Time       // last failed lease read, throttles further reads during an outage
	pinned  map[string]bool // buckets of the admission being assembled: never evicted (R2-B03)
	unsent  int             // charged admits on persisted buckets since the last flush: the spending fence of FlushAfter (R2-B01)

	dropped atomic.Int64
	stop    chan struct{}
	done    chan struct{}
}

var _ Limiter = (*Engine)(nil)

func New(c Config) (*Engine, error) {
	c = c.withDefaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	txOnly := c.TxStore != nil
	return &Engine{cfg: c, clk: c.Clock, kick: make(chan struct{}, 1), buckets: map[string]*bucket{}, pinned: map[string]bool{}, usage: map[usageKey]*UsageRow{},
		txOnly: txOnly, txb: map[uuid.UUID]*batch{}, txLast: map[uuid.UUID]time.Time{},
		oc: ovCache{m: map[uuid.UUID]cached{}, loads: map[uuid.UUID]*loadState{}}}, nil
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

// getLocked returns the local bucket, creating it; nil means the table is full and the caller must deny. Idle buckets (empty, nothing pending or in flight) are purged first; a purged persisted bucket is read again on its next use.
func (e *Engine) getLocked(k BucketKey, capacity float64, now time.Time) *bucket {
	lk := k.local()
	if b, ok := e.buckets[lk]; ok {
		return b
	}
	if len(e.buckets) >= e.cfg.MaxBuckets {
		for key, b := range e.buckets {
			if b.idle(now) && !e.pinned[key] {
				delete(e.buckets, key)
			}
		}
		if len(e.buckets) >= e.cfg.MaxBuckets {
			return nil
		}
	}
	b := &bucket{key: k, at: now, cap: capacity, persisted: persistedKind(k.Kind), loaded: !persistedKind(k.Kind)}
	e.buckets[lk] = b
	return b
}

// Start runs the flush loop until Close. Safe to omit in tests, which call Flush directly.
func (e *Engine) Start() {
	if e.txOnly {
		return // a TxStore flushes inside request transactions (Attach), never from a timer
	}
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

// Close stops the loop and drains: an unacknowledged batch, then every later snapshot, until nothing is left or ctx ends (shutdown and the
// end of a Lambda invocation). It returns an error when work remains, never a silent success (R2-B04).
func (e *Engine) Close(ctx context.Context) error {
	if e.stop != nil {
		close(e.stop)
		<-e.done
		e.stop = nil
	}
	return e.Flush(ctx)
}
