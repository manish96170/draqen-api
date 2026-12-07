package events

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// ErrCatchUpBusy: the pool already runs as many catch-up passes as its limiter allows (abandoned passes whose handler has not returned count). The stream was
// released with its back-off started; nothing waited for a pool connection.
var ErrCatchUpBusy = errors.New("events: too many catch-up passes in flight")

const (
	defaultMaxCatchUps = 2
	orphanLeakAfter    = 10 * time.Minute // an abandoned pass whose handler is still running after this long is reported as leaked
)

// CatchUpLimiter bounds the catch-up passes that run at once against one database pool, across every Dispatcher that shares it, abandoned passes included
// until their handler has really returned (it holds a pool connection until then). The composition root builds ONE with NewCatchUpLimiter per pool and injects it as DispatcherConfig.Limiter into every
// Dispatcher on that pool; a Dispatcher without one gets a private limiter (MaxCatchUps, default 2), which bounds only itself. A Go handler cannot be killed: a
// permanently hung one keeps its slot, which is reported as leaked (CatchUpHealth, consumer_catchup_orphans_leaked_total) so it can be alerted on and the process restarted.
type CatchUpLimiter struct {
	limit    int64
	inflight atomic.Int64
	peak     atomic.Int64
	mu       sync.Mutex
	orphans  map[uint64]*orphan
	seq      uint64
}

type orphan struct {
	at       time.Time
	reported bool
}

// NewCatchUpLimiter allows n concurrent passes (default 2); keep n well below the pool size.
func NewCatchUpLimiter(n int) *CatchUpLimiter {
	if n <= 0 {
		n = defaultMaxCatchUps
	}
	return &CatchUpLimiter{limit: int64(n), orphans: map[uint64]*orphan{}}
}

func (d *Dispatcher) limiter() *CatchUpLimiter {
	if l := d.lim.Load(); l != nil {
		return l
	}
	l := d.cfg.Limiter
	if l == nil {
		l = NewCatchUpLimiter(d.cfg.MaxCatchUps) // not shared: the composition root must inject one limiter per pool
	}
	d.lim.CompareAndSwap(nil, l)
	return d.lim.Load()
}

func (l *CatchUpLimiter) take() bool {
	for {
		n := l.inflight.Load()
		if n >= l.limit {
			return false
		}
		if l.inflight.CompareAndSwap(n, n+1) {
			for p := l.peak.Load(); n+1 > p && !l.peak.CompareAndSwap(p, n+1); p = l.peak.Load() {
			}
			return true
		}
	}
}

func (l *CatchUpLimiter) release() { l.inflight.Add(-1) }

func (l *CatchUpLimiter) addOrphan(at time.Time) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	l.orphans[l.seq] = &orphan{at: at}
	return l.seq
}

func (l *CatchUpLimiter) removeOrphan(id uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.orphans, id)
}

// reportLeaks returns how many orphans crossed orphanLeakAfter since the last call.
func (l *CatchUpLimiter) reportLeaks(now time.Time) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, o := range l.orphans {
		if !o.reported && now.Sub(o.at) > orphanLeakAfter {
			o.reported, n = true, n+1
		}
	}
	return n
}

// CatchUpHealth is the limiter's state: passes in flight, abandoned passes still inside a handler, and those that have been for longer than ten minutes.
type CatchUpHealth struct{ InFlight, Orphans, Leaked, Peak int }

func (l *CatchUpLimiter) health(now time.Time) (h CatchUpHealth) {
	l.mu.Lock()
	defer l.mu.Unlock()
	h.InFlight, h.Orphans, h.Peak = int(l.inflight.Load()), len(l.orphans), int(l.peak.Load())
	for _, o := range l.orphans {
		if now.Sub(o.at) > orphanLeakAfter {
			h.Leaked++
		}
	}
	return h
}

// CatchUpHealth is a health signal for the pool this dispatcher shares with the others: a non-zero Leaked means a handler has ignored its context for ten minutes.
func (d *Dispatcher) CatchUpHealth() CatchUpHealth { return d.limiter().health(d.cfg.Clock.Now()) }

// CatchUpOrphans is how many abandoned passes of this pool are still inside a handler that ignored its context.
func (d *Dispatcher) CatchUpOrphans() int { return d.CatchUpHealth().Orphans }
