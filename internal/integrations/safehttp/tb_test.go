package safehttp

import "github.com/manish96170/draqen-api/internal/platform/clock"

// tb wraps a breaker and remembers the last admission so the tests read as before.
type tb struct {
	*breaker
	last ticket
}

func newTB(c clock.Clock) *tb { return &tb{breaker: newBreaker(c)} }

func (x *tb) allow() error {
	tk, err := x.breaker.allow()
	if err == nil {
		x.last = tk
	}
	return err
}

func (x *tb) record(ok bool) { x.breaker.record(x.last, ok) }
