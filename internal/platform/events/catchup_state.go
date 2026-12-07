package events

import (
	"time"

	"github.com/google/uuid"
)

// The catch-up keeps no state in the process. Everything it needs is one row of outbox_relay_state per stream (queue, group, workspace), read and
// rewritten under that row's lock, so any consumer process can run a call and a restart or a cold instance loses nothing.
const (
	catchupLimit  = 1000 // stream rows per page
	opTimeout     = 10 * time.Second
	catchupCall   = 40 * time.Second // one call, all rounds
	leaseFor      = 60 * time.Second // longer than a call and its final write: a crashed or stuck holder frees the stream by itself
	maxReruns     = 2
	gapBackoff    = 2 * time.Second
	gapBackoffMax = time.Minute
	gapMaxAge     = time.Hour
	bootWindow    = 48 * time.Hour // the inbox window: a stream's first pass does not replay relayed rows older than the inbox remembers
)

// passBudget: after it a pass stops between pages and resumes at its durable cursor on the next call (a variable so a test can shrink it).
var passBudget = 20 * time.Second

// catchKey is one stream: the outbox rows of a workspace (or the instance) that route to a queue, whatever their ordering key. A stream per ordering key would
// be one durable row per entity and could never be forgotten.
type catchKey struct {
	queue string
	ws    uuid.UUID
}

func (k catchKey) name() string {
	w := "instance"
	if k.ws != uuid.Nil {
		w = k.ws.String()
	}
	return "catchup:" + k.queue + ":" + w
}

// catchState is the durable state of one stream. Tip: every outbox row of the stream at or below it is handled (verified by a read of Postgres, never by a
// hint). Cursor: where the pass under way resumes; Blocked: this pass found an unrelayed row above Tip, so Tip stays where it is until the pass ends.
type catchState struct {
	Tip      Position `json:"tip"`
	Cursor   Position `json:"cursor"`
	Blocked  bool     `json:"blocked,omitempty"`
	Boot     bool     `json:"boot,omitempty"`      // no pass has finished yet: read only rows the inbox can still dedupe
	GapSince int64    `json:"gap_since,omitempty"` // unix micros of the first pass that ended behind an unrelayed row
	NextAt   int64    `json:"next_at,omitempty"`   // no pass starts before it (back-off)
	Backoff  int64    `json:"backoff,omitempty"`   // nanoseconds, the next back-off
	Token    string   `json:"token,omitempty"`     // lease holder
	Until    int64    `json:"until,omitempty"`     // lease end, unix micros
	Rerun    bool     `json:"rerun,omitempty"`     // a caller found the lease taken: the holder reads once more before it lets go
}

type leaseResult int

const (
	leaseOK leaseResult = iota
	leaseBusy
	leaseBackoff
)

type outcome int

const (
	outClean      outcome = iota // the stream was read to its end and every row is handled
	outUnresolved                // read to its end, an unrelayed row blocks the tip
	outUnfinished                // out of budget: the cursor resumes it
	outFailed                    // an error: the progress made is kept
)

func bootState() catchState { return catchState{Boot: true} }

// acquire is the lease rule. A call inside the back-off does nothing; a live lease of another holder is not taken, it is told to read once more.
func (s catchState) acquire(now time.Time, token string, gated bool) (catchState, leaseResult) {
	if gated && now.UnixMicro() < s.NextAt {
		return s, leaseBackoff
	}
	if s.Token != "" && s.Token != token && now.UnixMicro() < s.Until {
		s.Rerun = true
		return s, leaseBusy
	}
	s.Token, s.Until, s.Rerun = token, now.Add(leaseFor).UnixMicro(), false
	return s, leaseOK
}

// progress records what a holder has verified so far. A holder whose lease was taken over (it ran out) is refused and must stop.
func (s catchState) progress(token string, now time.Time, from catchState) (catchState, bool) {
	if s.Token != token {
		return s, false
	}
	s.Tip, s.Cursor, s.Blocked, s.Boot = from.Tip, from.Cursor, from.Blocked, from.Boot
	s.Until = now.Add(leaseFor).UnixMicro()
	return s, true
}

// finish ends a pass. When a caller asked for another read (and the budget allows) the lease is kept and again is true; else the lease is released.
func (s catchState) finish(token string, now time.Time, reruns int, end func(final bool) catchState) (next catchState, again, ok bool) {
	if s.Token != token {
		return s, false, false
	}
	again = s.Rerun && reruns > 0
	next = end(!again)
	next.Rerun, next.Token, next.Until = false, "", 0
	if again {
		next.Token, next.Until = token, now.Add(leaseFor).UnixMicro()
	}
	return next, again, true
}

// ended is the state a pass leaves behind: a clean pass clears the back-off, an unresolved or failed one raises it (2 s, doubling to 60 s), once per call.
func (s catchState) ended(now time.Time, out outcome, final bool) catchState {
	switch {
	case out == outClean:
		s.GapSince, s.NextAt, s.Backoff = 0, 0, 0
	case out == outUnfinished || !final:
	default:
		if out == outUnresolved && s.GapSince == 0 {
			s.GapSince = now.UnixMicro()
		}
		b := time.Duration(s.Backoff)
		if b <= 0 {
			b = gapBackoff
		}
		s.NextAt, s.Backoff = now.Add(b).UnixMicro(), int64(min(2*b, gapBackoffMax))
	}
	return s
}
