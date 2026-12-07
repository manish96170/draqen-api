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
// later passes and CatchUpDue until it is relayed (and handled) or forgotten. The next pass starts again at the tip, so rows relayed meanwhile below the
// cursor are seen.
func (d *Dispatcher) complete(ctx context.Context, r *catchRun) (outcome, error) {
	st := &r.st
	if err := d.settlePend(ctx, r); err != nil { // the blockers may be relayed by now, whichever call saw them
		return outFailed, err
	}
	out, now := outClean, d.cfg.Clock.Now()
	if st.Blocked {
		out = outUnresolved
		if st.GapSince != 0 && now.Sub(time.UnixMicro(st.GapSince)) > gapMaxAge {
			out, st.Tip, st.GapSince = outClean, st.Cursor, 0
			d.abandonGap(ctx, r, now)
		}
	}
	st.Cursor, st.Blocked, st.Boot = st.Tip, false, false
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
// does later. A row found relayed is handled now and forgotten only after its handler succeeded (a failing handler keeps it, and fails the pass after the scan).
// A position is forgotten only because this very query checked it: it is gone, or it is still unrelayed and older than gapKeep. A query that fails forgets nothing.
func (d *Dispatcher) recheck(ctx context.Context, r *catchRun) (first error) {
	st := &r.st
	if len(st.Gaps) == 0 {
		return nil
	}
	ps := make([]Position, len(st.Gaps))
	for i, g := range st.Gaps {
		ps[i] = g.Pos
	}
	var rows []outbound
	if err := d.bounded(ctx, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, ps); return e }); err != nil {
		return err
	}
	seen := map[Position]outbound{}
	for _, row := range rows {
		seen[row.pos] = row
	}
	now, kept, forgotten := d.cfg.Clock.Now(), st.Gaps[:0:0], 0
	for i, g := range st.Gaps {
		row, found := seen[g.Pos]
		switch {
		case !found || (!row.relayed && now.Sub(time.UnixMicro(g.At)) > gapKeep):
			forgotten++
		case !row.relayed:
			kept = append(kept, g)
		default:
			if err := r.stopped(ctx); err != nil {
				st.Gaps = append(kept, st.Gaps[i:]...)
				return err
			}
			if err := d.feed(ctx, r.k, row); err != nil {
				kept, first = append(kept, g), err
				continue
			}
			r.n.Add(1)
			d.count(ctx, "consumer_catchup_recovered_total", 1, r.k)
		}
	}
	d.count(ctx, "consumer_catchup_abandoned_forgotten_total", forgotten, r.k)
	st.Gaps = kept
	return first
}
