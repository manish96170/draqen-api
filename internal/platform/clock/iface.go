package clock

import (
	"sync"
	"time"
)

// Clock is the time source; Now returns UTC.
type Clock interface{ Now() time.Time }

// FakeClock is a manually advanced clock for tests.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}
