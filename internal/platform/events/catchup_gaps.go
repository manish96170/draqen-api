package events

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// noteUnrelayed remembers (a bounded number of) the unrelayed rows this read found: if the stream gives up on them they become abandoned positions.
func (r *catchRun) noteUnrelayed(p Position) {
	if len(r.unrel) < maxGapRows {
		r.unrel = append(r.unrel, p)
	} else {
		r.unrelMore++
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
	out, now := outClean, d.cfg.Clock.Now()
	if st.Blocked {
		out = outUnresolved
		if st.GapSince != 0 && now.Sub(time.UnixMicro(st.GapSince)) > gapMaxAge {
			out, st.Tip = outClean, st.Cursor
			d.abandonGap(ctx, r, now)
		}
	}
	st.Cursor, st.Blocked, st.Boot = st.Tip, false, false
	r.unrel, r.unrelMore = nil, 0
	if err := d.recheck(ctx, r, now); err != nil {
		return outFailed, err
	}
	return out, nil
}

func (d *Dispatcher) abandonGap(ctx context.Context, r *catchRun, now time.Time) {
	st := &r.st
	d.count(ctx, "consumer_catchup_unresolved_total", 1, r.k)
	d.count(ctx, "consumer_catchup_abandoned_rows_total", len(r.unrel), r.k)
	d.count(ctx, "consumer_catchup_abandoned_overflow_total", r.unrelMore, r.k)
	have := map[Position]bool{}
	for _, g := range st.Gaps {
		have[g.Pos] = true
	}
	for _, p := range r.unrel {
		if !have[p] {
			st.Gaps = append(st.Gaps, Gap{p, now.UnixMicro()})
		}
	}
	if over := len(st.Gaps) - maxGaps; over > 0 {
		st.Gaps = st.Gaps[over:]
		d.count(ctx, "consumer_catchup_abandoned_overflow_total", over, r.k)
	}
}

// recheck reads the abandoned positions of the stream (at most maxGaps rows, one query) and handles the ones relayed since; a position that is relayed and fed,
// no longer exists or is older than gapKeep is forgotten, the others stay.
func (d *Dispatcher) recheck(ctx context.Context, r *catchRun, now time.Time) error {
	st := &r.st
	if len(st.Gaps) == 0 {
		return nil
	}
	var ps []Position
	var kept []Gap
	for _, g := range st.Gaps {
		if now.Sub(time.UnixMicro(g.At)) <= gapKeep {
			ps = append(ps, g.Pos)
			kept = append(kept, g)
		}
	}
	d.count(ctx, "consumer_catchup_abandoned_forgotten_total", len(st.Gaps)-len(kept), r.k)
	st.Gaps = kept
	if len(ps) == 0 {
		return nil
	}
	var rows []outbound
	if err := d.bounded(ctx, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, ps); return e }); err != nil {
		return err
	}
	open, done := map[Position]bool{}, map[Position]bool{}
	for _, row := range rows {
		if !row.relayed {
			open[row.pos] = true
			continue
		}
		if err := r.stopped(ctx); err != nil {
			return err
		}
		if err := d.feed(ctx, r.k, row); err != nil {
			return err
		}
		r.n.Add(1)
		d.count(ctx, "consumer_catchup_recovered_total", 1, r.k)
		done[row.pos] = true
	}
	kept = nil
	for _, g := range st.Gaps {
		if open[g.Pos] {
			kept = append(kept, g)
		} else if !done[g.Pos] {
			d.count(ctx, "consumer_catchup_abandoned_forgotten_total", 1, r.k)
		}
	}
	st.Gaps = kept
	return nil
}
