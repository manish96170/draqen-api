package events

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// noteUnrelayed remembers (a bounded number of) the unrelayed rows this read found: if the stream gives up on them they become abandoned positions.
func (r *catchRun) noteUnrelayed(p Position) {
	if len(r.st.Pend) < maxGapRows {
		r.st.Pend = append(r.st.Pend, p)
	} else {
		r.st.PendMore++
	}
}

func (d *Dispatcher) count(ctx context.Context, name string, v int, k catchKey) {
	if v > 0 && d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, name, float64(v), obs.Dim{Key: "queue", Value: k.queue})
	}
}

// complete closes a pass that read the stream to its end. An unrelayed row blocks the tip until it is relayed, up to one hour from the first pass that was
// blocked by one. Then it is given up, explicitly: its position is recorded in the stream's durable state (Gaps, kept gapKeep), counted, and rechecked by
// later passes and CatchUpDue until it is relayed (and handled) or forgotten. While the blockers are all remembered (Pend) the next pass goes on from the cursor and
// rereads them by position; when there were more than are remembered it starts again at the tip, so rows relayed meanwhile below the cursor are seen.
func (d *Dispatcher) complete(ctx context.Context, r *catchRun) (outcome, error) {
	st := &r.st
	end, cancel := recheckScope(ctx) // what is left of the pass's attempts, a quarter of what is left of the call
	err := d.settlePend(ctx, r, end)
	cancel()
	if err != nil { // the blockers may be relayed by now, whichever call saw them
		return outFailed, err
	}
	out, now := outClean, d.cfg.Clock.Now()
	st.Boot = false
	if st.Blocked {
		out = outUnresolved
		// The tip jumps over the blockers (the expiry) only if this pass read the rows from the tip. A pass that went on from a kept cursor did not look for a row that
		// committed below it since (the commit order forbids it, the instance stream does not prove it): the expiry waits for a pass from the tip.
		switch {
		case st.Fresh && st.GapSince != 0 && now.Sub(time.UnixMicro(st.GapSince)) > gapMaxAge:
			out, st.Tip, st.GapSince = outClean, st.Cursor, 0
			d.abandonGap(ctx, r, now)
		case st.PendMore == 0 && now.Sub(time.UnixMicro(st.FullAt)) < fullEvery:
			// every blocker is in Pend: the next pass goes on from the cursor, it does not read the healthy rows behind them again. At least every fullEvery a pass starts
			// again at the tip.
			st.Fresh = false
			return out, nil
		}
	}
	st.Cursor, st.Blocked, st.FullAt, st.Fresh = st.Tip, false, 0, false // the pass that starts from the tip next is a full one
	st.Pend, st.PendMore = nil, 0
	return out, nil
}

func (d *Dispatcher) abandonGap(ctx context.Context, r *catchRun, now time.Time) {
	st := &r.st
	d.count(ctx, "consumer_catchup_unresolved_total", 1, r.k)
	d.count(ctx, "consumer_catchup_abandoned_rows_total", len(r.st.Pend), r.k)
	d.count(ctx, "consumer_catchup_abandoned_overflow_total", st.PendMore, r.k)
	have := map[Position]bool{}
	for _, g := range st.Gaps {
		have[g.Pos] = true
	}
	for _, p := range st.Pend {
		if !have[p] {
			st.Gaps = append(st.Gaps, Gap{p, now.UnixMicro()})
		}
	}
	if over := len(st.Gaps) - maxGaps; over > 0 {
		st.Gaps = st.Gaps[over:]
		d.count(ctx, "consumer_catchup_abandoned_overflow_total", over, r.k)
	}
}

// recheck is the first thing every lease-taking pass does with the abandoned positions of the stream: one query for at most maxGaps rows, whatever the main scan
// does later. A row found relayed is handled now and its position dropped only after its handler succeeded (a failing handler keeps it). A position is forgotten only
// because this very query checked it: it is gone, or it is still unrelayed and older than gapKeep; a failed query forgets nothing. The rechecks have their own budget:
// a quarter of the call and maxRecheckFeeds Deliver attempts per pass, starting where the last pass stopped, so slow or failing handlers neither starve the main scan nor
// each other.
func (d *Dispatcher) recheck(ctx context.Context, r *catchRun) (first error) {
	st := &r.st
	n := len(st.Gaps)
	if n == 0 {
		return nil
	}
	scope := r.scope
	if scope == nil {
		return nil
	}
	ps := make([]Position, n)
	for i, g := range st.Gaps {
		ps[i] = g.Pos
	}
	var rows []outbound
	if err := d.bounded(scope, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, ps); return e }); err != nil {
		return err
	}
	seen := map[Position]outbound{}
	for _, row := range rows {
		seen[row.pos] = row
	}
	now, off, last, forgotten := d.cfg.Clock.Now(), st.GapOff%n, -1, 0
	gone := make([]bool, n)
	for i := 0; i < n; i++ {
		idx := (off + i) % n
		g := st.Gaps[idx]
		row, found := seen[g.Pos]
		switch {
		case !found || (!row.relayed && now.Sub(time.UnixMicro(g.At)) > gapKeep):
			gone[idx], forgotten = true, forgotten+1
		case row.relayed && r.spend(scope):
			if err := r.stopped(ctx); err != nil {
				return err
			}
			last = idx
			if err := d.feed(scope, r.k, row); err != nil {
				first = err
				continue
			}
			gone[idx] = true
			r.n.Add(1)
			d.count(ctx, "consumer_catchup_recovered_total", 1, r.k)
		}
	}
	var kept []Gap
	var keptIdx []int
	for i, g := range st.Gaps {
		if !gone[i] {
			kept, keptIdx = append(kept, g), append(keptIdx, i)
		}
	}
	d.count(ctx, "consumer_catchup_abandoned_forgotten_total", forgotten, r.k)
	st.Gaps, st.GapOff = kept, after(keptIdx, last, off, n)
	return first
}
