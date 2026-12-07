package events

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// minRecheck is the least time worth giving the rechecks: below it they are skipped for this pass (nobody was attempted, so nobody loses a turn).
const minRecheck = 5 * time.Millisecond

// recheckScope is the time the rechecks of abandoned and pending positions may use in one pass: a quarter of what is left of the call, at most a quarter of a whole
// call, and nothing when that is less than minRecheck (the scope is then nil and the pass rechecks nothing). So three quarters of what is left always remain for the main
// scan, however short the caller's deadline is. (Context deadlines are real time, hence the system clock.)
func recheckScope(ctx context.Context) (context.Context, context.CancelFunc) {
	share := catchupCall / 4
	if dl, ok := ctx.Deadline(); ok {
		share = min(share, dl.Sub(clock.System().Now())/4)
	}
	if share < minRecheck {
		return nil, func() {}
	}
	return context.WithTimeout(ctx, share)
}

// startClock starts the one hour expiry of a stream that is held back by handler failures, if it is not running.
func (r *catchRun) startClock(now time.Time) {
	if r.st.GapSince == 0 {
		r.st.GapSince = now.UnixMicro()
	}
}

// spend takes one of the Deliver attempts a pass may make on abandoned and pending positions.
func (r *catchRun) spend(scope context.Context) bool {
	if scope == nil || r.attempts >= maxRecheckFeeds || scope.Err() != nil {
		return false
	}
	r.attempts++
	return true
}

// after is the position in the kept list where the next recheck starts: right behind the last position attempted (original index last, or -1 for none: unchanged).
func after(kept []int, last, off, n int) int {
	if last < 0 || n == 0 {
		return off
	}
	c := 0
	for _, i := range kept {
		if i <= last {
			c++
		}
	}
	if len(kept) == 0 {
		return 0
	}
	return c % len(kept)
}
