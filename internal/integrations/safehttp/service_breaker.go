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

// breaker opens after 5 failures whose age is below 30 s (a failure aged exactly 30 s no longer counts), stays open
// for 30 s (a probe is allowed at exactly 30 s), then lets one probe through. Successes do not clear the window.
type breaker struct {
	mu       sync.Mutex
	clk      clock.Clock
	state    bstate
	fails    []time.Time
	openedAt time.Time
}

func newBreaker(c clock.Clock) *breaker { return &breaker{clk: c} }

func (b *breaker) allow() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case open:
		if b.clk.Now().Sub(b.openedAt) < breakerCooldown {
			return ErrBreakerOpen
		}
		b.state = halfOpen
	case halfOpen:
		return ErrBreakerOpen
	}
	return nil
}

func (b *breaker) record(ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.clk.Now()
	switch b.state {
	case halfOpen:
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
		for _, t := range b.fails {
			if now.Sub(t) < breakerWindow {
				keep = append(keep, t)
			}
		}
		b.fails = append(keep, now)
		if len(b.fails) >= breakerFailures {
			b.state, b.openedAt, b.fails = open, now, nil
		}
	}
}

// skip ends an admitted call that says nothing about the remote (blocked target, caller cancelled).
func (b *breaker) skip() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == halfOpen {
		b.state = open
	}
}
