package events

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// minRecheck is the least share of the call worth running the rechecks in; below it a pass only probes.
const minRecheck = 5 * time.Millisecond

// probeTime is the longest a probe may take, and at most a quarter of what is left of the caller's deadline.
const probeTime = time.Millisecond

const (
	probeGaps = iota + 1
	probePend
)

// remaining is what is left of the caller's deadline (real time: context deadlines are, hence the system clock); a call with no deadline has the whole call.
func remaining(ctx context.Context) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		return dl.Sub(clock.System().Now())
	}
	return catchupCall
}

// budget sets up the rechecks of one pass. They share ONE parent scope: a quarter of what is left of the call, at most a quarter of a whole call; the abandoned positions
// get at most half of it and five Deliver attempts, the pending rows (at the start of the pass and at its end) the other half and five. So three quarters of what is left
// always remain for the main scan. When a quarter is below minRecheck there is no parent: the pass probes instead (probeOne).
func (r *catchRun) budget(ctx context.Context) context.CancelFunc {
	r.parent, r.share, r.probe, r.probeOK = nil, 0, 0, false
	r.gapFeeds, r.pendFeeds = maxRecheckFeeds/2, maxRecheckFeeds/2
	share := min(catchupCall/4, remaining(ctx)/4)
	if share >= minRecheck {
		var cancel context.CancelFunc
		r.parent, cancel = context.WithTimeout(ctx, share)
		r.share = share
		return cancel
	}
	r.gapFeeds, r.pendFeeds = 0, 0
	nGaps, nPend := len(r.st.Gaps), 0
	if r.st.Blocked {
		nPend = len(r.st.Pend)
	}
	switch {
	case nGaps > 0 && (nPend == 0 || r.st.ProbeGap):
		r.probe, r.gapFeeds = probeGaps, 1
	case nPend > 0:
		r.probe, r.pendFeeds = probePend, 1
	}
	return func() {}
}

// family is the scope of the abandoned positions (gaps) or of the pending rows at the start of the pass: half of the parent scope, or the probe's. It is cancelled by its
// user as soon as the family is done, the abandoned positions before the pending rows start.
func (r *catchRun) family(ctx context.Context, gaps bool) (context.Context, context.CancelFunc) {
	switch {
	case r.parent != nil:
		return context.WithTimeout(r.parent, r.share/2)
	case r.probe == probeGaps && gaps, r.probe == probePend && !gaps:
		if t := min(probeTime, remaining(ctx)/4); t > 0 {
			return context.WithTimeout(ctx, t)
		}
	}
	return nil, func() {}
}

// spend takes one of the Deliver attempts a family has left in this pass.
func spend(scope context.Context, left *int) bool {
	if scope == nil || *left <= 0 || scope.Err() != nil {
		return false
	}
	*left--
	return true
}

// startClock starts the one hour expiry of a stream that is held back by handler failures, if it is not running.
func (r *catchRun) startClock(now time.Time) {
	if r.st.GapSince == 0 {
		r.st.GapSince = now.UnixMicro()
	}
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
