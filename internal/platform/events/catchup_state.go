package events

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// The catch-up keeps no state in the process. Everything it needs is one row of outbox_relay_state per stream (queue, group, workspace), read and
// rewritten under that row's lock, so any consumer process can run a call and a restart or a cold instance loses nothing.
const (
	leaseFor        = 60 * time.Second // longer than a call and its final write: a crashed or stuck holder frees the stream by itself
	maxReruns       = 2
	maxRecheckFeeds = 10 // Deliver attempts per pass on abandoned and pending positions: the main scan never waits behind them
	maxFeedFails    = 5  // consecutive handler failures that end a pass: the handler or the database is down, the rows are not bad
	gapBackoff      = 2 * time.Second
	gapBackoffMax   = time.Minute
	gapMaxAge       = time.Hour
	gapKeep         = 24 * time.Hour  // an abandoned position is rechecked this long, then forgotten
	gapRecheck      = time.Minute     // between two rechecks of a stream whose only work is abandoned positions
	maxGaps         = 200             // abandoned positions kept per stream
	fullEvery       = 5 * time.Minute // a pass that ends behind remembered blockers reads from the tip again at least this often
)

// catchupLimit (stream rows per page) and maxGapRows (unrelayed positions a pass remembers, abandoned positions recorded per expiry) are variables so a test can shrink them.
var (
	catchupLimit = 1000
	maxGapRows   = 100
	opTimeout    = 10 * time.Second // every database call and every handler call
	catchupCall  = 40 * time.Second // one call, all rounds
)

// passBudget: after it a pass stops between pages and resumes at its durable cursor on the next call (a variable so a test can shrink it).
var passBudget = 20 * time.Second

// abandonGrace: how long a call that ran out of time waits for a pass that honours its context before it gives the pass up (a handler that ignores its context).
var abandonGrace = 500 * time.Millisecond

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
	Tip      Position   `json:"tip"`
	Cursor   Position   `json:"cursor"`
	Blocked  bool       `json:"blocked,omitempty"`
	Pend     []Position `json:"pend,omitempty"`      // the unrelayed rows (at most maxGapRows) this pass found above the tip
	PendMore int        `json:"pend_more,omitempty"` // how many more: the pass cannot be settled by looking at them
	Boot     bool       `json:"boot,omitempty"`      // no pass has finished yet (its replayed rows are counted)
	Due      bool       `json:"due,omitempty"`       // work remains (a failed, unfinished or blocked pass, a pass under way, an unserved request): CatchUpDue picks the stream up
	GapSince int64      `json:"gap_since,omitempty"` // unix micros of the first pass that ended behind an unrelayed row
	NextAt   int64      `json:"next_at,omitempty"`   // no pass starts before it (back-off)
	Backoff  int64      `json:"backoff,omitempty"`   // nanoseconds, the next back-off
	Token    string     `json:"token,omitempty"`     // lease holder
	Until    int64      `json:"until,omitempty"`     // lease end, unix micros
	Req      int64      `json:"req,omitempty"`       // requests: raised by every caller that found the lease taken
	Last     int64      `json:"last,omitempty"`      // unix micros of the last pass that took the lease: CatchUpDue serves the stream that has waited longest first
	Gaps     []Gap      `json:"gaps,omitempty"`      // positions given up after the one hour expiry: durable evidence, rechecked until relayed or gapKeep
	GapOff   int        `json:"gap_off,omitempty"`   // where the next recheck of the abandoned positions starts: every position gets its turn
	PendOff  int        `json:"pend_off,omitempty"`  // the same for the pending rows
	FullAt   int64      `json:"full_at,omitempty"`   // unix micros: when the pass that last read from the tip ended behind blockers (a late commit below the cursor is found by the next full one)
	Fresh    bool       `json:"fresh,omitempty"`     // the pass under way started at the tip: only then may the tip jump to the cursor (late commits below it were looked for)
	Obs      int64      `json:"obs,omitempty"`       // the requests the read under way started after; Req > Obs is a request it may have missed
}

// parseCatchName is name() read back: catchup:<queue>:<workspace|instance>.
func parseCatchName(n string) (k catchKey, ok bool) {
	rest, found := strings.CutPrefix(n, "catchup:")
	i := strings.LastIndex(rest, ":")
	if !found || i < 0 {
		return k, false
	}
	k.queue = rest[:i]
	if w := rest[i+1:]; w != "instance" {
		id, err := uuid.Parse(w)
		if err != nil {
			return k, false
		}
		k.ws = id
	}
	return k, true
}

// Gap is a position the stream gave up on after the expiry: an unrelayed row the tip was moved over. At is when.
type Gap struct {
	Pos Position `json:"p"`
	At  int64    `json:"at"`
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

func bootState() catchState { return catchState{Boot: true, Due: true} }

// acquire is the lease rule. A call inside the back-off does nothing; a live lease of another holder is not taken, it is told to read once more.
func (s catchState) acquire(now time.Time, token string, gated bool) (catchState, leaseResult) {
	if gated && now.UnixMicro() < s.NextAt {
		return s, leaseBackoff
	}
	if s.Token != "" && s.Token != token && now.UnixMicro() < s.Until {
		s.Req, s.Due = s.Req+1, true
		return s, leaseBusy
	}
	s.Token, s.Until, s.Obs, s.Due, s.Last = token, now.Add(leaseFor).UnixMicro(), s.Req, true, now.UnixMicro()
	return s, leaseOK
}

// progress records what a holder has verified so far. A holder whose lease was taken over (it ran out) is refused and must stop.
func (s catchState) progress(token string, now time.Time, from catchState) (catchState, bool) {
	if s.Token != token {
		return s, false
	}
	s.Tip, s.Cursor, s.Blocked, s.Boot, s.Gaps, s.Pend, s.PendMore = from.Tip, from.Cursor, from.Blocked, from.Boot, from.Gaps, from.Pend, from.PendMore
	s.GapOff, s.PendOff, s.FullAt, s.Fresh = from.GapOff, from.PendOff, from.FullAt, from.Fresh
	s.Until = now.Add(leaseFor).UnixMicro()
	return s, true
}

// finish ends a read. A request that arrived after the read started (Req > Obs) may have been missed: with reruns left the holder keeps the lease and reads
// again (the new read observes every request so far); without, the request stays pending (Due) for the next call or CatchUpDue. end gets the stored state.
func (s catchState) finish(token string, now time.Time, reruns int, end func(cur catchState, final bool) catchState) (next catchState, again, ok bool) {
	if s.Token != token {
		return s, false, false
	}
	pending := s.Req > s.Obs
	again = pending && reruns > 0
	next = end(s, !again)
	next.Req, next.Obs, next.Token, next.Until = s.Req, s.Obs, "", 0
	if again {
		next.Token, next.Until, next.Obs, next.Due = token, now.Add(leaseFor).UnixMicro(), s.Req, true
	} else if pending {
		next.Due = true
	}
	return next, again, true
}

// ended is the state a pass leaves behind: a clean pass clears the back-off, an unresolved or failed one raises it (2 s, doubling to 60 s), once per call.
func (s catchState) ended(now time.Time, out outcome, final bool) catchState {
	s.Due = out != outClean
	switch {
	case out == outClean:
		s.GapSince, s.NextAt, s.Backoff = 0, 0, 0
		if len(s.Gaps) > 0 { // abandoned positions are rechecked at a slow pace, by CatchUpDue too
			s.Due, s.NextAt = true, now.Add(gapRecheck).UnixMicro()
		}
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
