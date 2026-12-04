package safehttp

import (
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const (
	breakerFailures = 5
	breakerWindow   = 30 * time.Second
	breakerCooldown = 30 * time.Second
)

type bstate int

const (
	closed bstate = iota
	open
	halfOpen
)

// ticket identifies one admission. Every state change bumps the generation, so a call admitted before the circuit
// opened cannot resolve a later half-open state; only the admitted probe can.
type ticket struct {
	gen   uint64
	probe bool
}

// breaker opens after 5 failures whose age is below 30 s (a failure aged exactly 30 s no longer counts), stays open
// for 30 s (a probe is allowed at exactly 30 s), then lets one probe through. Successes do not clear the window.
type breaker struct {
	mu       sync.Mutex
	clk      clock.Clock
	state    bstate
	gen      uint64
	fails    []time.Time
	openedAt time.Time
}

func newBreaker(c clock.Clock) *breaker { return &breaker{clk: c} }

func (b *breaker) allow() (ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case open:
		if b.clk.Now().Sub(b.openedAt) < breakerCooldown {
			return ticket{}, ErrBreakerOpen
		}
		b.state = halfOpen
		b.gen++
		return ticket{gen: b.gen, probe: true}, nil
	case halfOpen:
		return ticket{}, ErrBreakerOpen
	}
	return ticket{gen: b.gen}, nil
}

func (b *breaker) record(t ticket, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t.gen != b.gen {
		return
	}
	now := b.clk.Now()
	switch b.state {
	case halfOpen:
		b.gen++
		if ok {
			b.state, b.fails = closed, nil
			return
		}
		b.state, b.openedAt = open, now
	case closed:
		if ok {
			return
		}
		keep := b.fails[:0]
		for _, f := range b.fails {
			if now.Sub(f) < breakerWindow {
				keep = append(keep, f)
			}
		}
		b.fails = append(keep, now)
		if len(b.fails) >= breakerFailures {
			b.state, b.openedAt, b.fails = open, now, nil
			b.gen++
		}
	}
}

// skip ends an admitted call that says nothing about the remote (blocked target, caller cancelled).
func (b *breaker) skip(t ticket) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t.probe && t.gen == b.gen && b.state == halfOpen {
		b.state = open
		b.gen++
	}
}
