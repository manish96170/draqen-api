package events

import "errors"

// ErrCatchUpBusy: this process already runs as many catch-up passes as DispatcherConfig.MaxCatchUps allows (abandoned passes whose handler has not returned count).
// The stream was released with its back-off started; nothing waited for a pool connection.
var ErrCatchUpBusy = errors.New("events: too many catch-up passes in flight")

const defaultMaxCatchUps = 2

func (d *Dispatcher) takeSlot() bool {
	limit := int64(d.cfg.MaxCatchUps)
	if limit <= 0 {
		limit = defaultMaxCatchUps
	}
	for {
		n := d.inflight.Load()
		if n >= limit {
			return false
		}
		if d.inflight.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// CatchUpOrphans is how many abandoned passes are still inside a handler that ignored its context: they hold a slot, and a connection, until it returns.
func (d *Dispatcher) CatchUpOrphans() int { return int(d.orphans.Load()) }
