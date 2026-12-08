package providers

import (
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// State is the circuit state.
type State int

const (
	Closed State = iota
	Open
	HalfOpen
)

func (s State) String() string { return [...]string{"closed", "open", "half_open"}[s] }

// BreakerConfig holds the thresholds (RULE-5: 5 consecutive transient failures open the circuit for 60 s).
type BreakerConfig struct {
	Threshold  int           // consecutive counted failures that open the circuit
	OpenFor    time.Duration // time open before one probe is admitted
	MaxProbes  int           // concurrent probes admitted while half-open
	CloseAfter int           // successful probes needed to close
}

// DefaultBreakerConfig is the RULE-5 setting with one probe at a time.
func DefaultBreakerConfig() BreakerConfig {
	return BreakerConfig{Threshold: 5, OpenFor: 60 * time.Second, MaxProbes: 1, CloseAfter: 1}
}

func (c BreakerConfig) norm() BreakerConfig {
	d := DefaultBreakerConfig()
	if c.Threshold <= 0 {
		c.Threshold = d.Threshold
	}
	if c.OpenFor <= 0 {
		c.OpenFor = d.OpenFor
	}
	if c.MaxProbes <= 0 {
		c.MaxProbes = d.MaxProbes
	}
	if c.CloseAfter <= 0 {
		c.CloseAfter = d.CloseAfter
	}
	return c
}

// Ticket is an admission to call the provider; hand it back to Done exactly once.
type Ticket struct {
	gen   uint64
	probe bool
}

// Breaker is a circuit breaker for one provider. It is safe for concurrent use.
type Breaker struct {
	clk clock.Clock
	cfg BreakerConfig

	mu       sync.Mutex
	state    State
	gen      uint64
	fails    int
	openedAt time.Time
	probes   int
	okProbes int
}

// NewBreaker returns a closed breaker timed by clk.
func NewBreaker(clk clock.Clock, cfg BreakerConfig) *Breaker {
	return &Breaker{clk: clk, cfg: cfg.norm()}
}

// State returns the current state (an elapsed open period shows as half-open).
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refresh()
	return b.state
}

// Allow admits a call or returns ErrCircuitOpen.
func (b *Breaker) Allow() (Ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refresh()
	switch b.state {
	case Open:
		return Ticket{}, ErrCircuitOpen
	case HalfOpen:
		if b.probes >= b.cfg.MaxProbes {
			return Ticket{}, ErrCircuitOpen
		}
		b.probes++
		return Ticket{gen: b.gen, probe: true}, nil
	}
	return Ticket{gen: b.gen}, nil
}

// Done settles a ticket. Failures that do not count (neutral) release a probe without a verdict.
func (b *Breaker) Done(t Ticket, c Class) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t.gen != b.gen {
		return
	}
	switch {
	case t.probe:
		b.probes--
		b.probeResult(c)
	case b.state == Closed && c == ClassNone:
		b.fails = 0
	case b.state == Closed && c.CountsForBreaker():
		b.fails++
		if b.fails >= b.cfg.Threshold {
			b.trip()
		}
	}
}

func (b *Breaker) probeResult(c Class) {
	switch {
	case c == ClassNone:
		b.okProbes++
		if b.okProbes >= b.cfg.CloseAfter {
			b.move(Closed)
		}
	case c.CountsForBreaker():
		b.trip()
	}
}

func (b *Breaker) refresh() {
	if b.state == Open && !b.clk.Now().Before(b.openedAt.Add(b.cfg.OpenFor)) {
		b.move(HalfOpen)
	}
}

func (b *Breaker) trip() {
	b.move(Open)
	b.openedAt = b.clk.Now()
}

func (b *Breaker) move(s State) {
	b.state, b.gen = s, b.gen+1
	b.fails, b.probes, b.okProbes = 0, 0, 0
}
