package events

import "context"

// settlePend rereads, by position, the unrelayed rows (at most maxGapRows) the pass under way has seen above its tip, at its start (a pass resumed by a later call, or
// one that keeps failing further on and never reaches its end) and at its end (before the blockers are judged). A row relayed since is handled; when none is left and
// none was beyond the limit, every row up to the cursor is handled and the tip moves there. A row whose handler fails stays pending and fails the pass after its
// scan (r.pendErr): it never stops the scan. A pass that saw more than the limit is never restarted: it keeps moving forward, ends behind them, and the expiry
// (one hour) records the first ones as abandoned positions and counts the rest as overflow.
func (d *Dispatcher) settlePend(ctx context.Context, r *catchRun) error {
	st := &r.st
	if !st.Blocked || len(st.Pend) == 0 {
		return nil
	}
	var rows []outbound
	if err := d.bounded(ctx, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, st.Pend); return e }); err != nil {
		r.pendErr = err
		return nil
	}
	open := map[Position]bool{}
	for _, row := range rows {
		if !row.relayed {
			open[row.pos] = true
			continue
		}
		if err := r.stopped(ctx); err != nil {
			return err
		}
		if err := d.feed(ctx, r.k, row); err != nil {
			open[row.pos], r.pendErr = true, err
			continue
		}
		r.n.Add(1)
	}
	var left []Position
	for _, p := range st.Pend {
		if open[p] {
			left = append(left, p)
		}
	}
	st.Pend = left
	if len(left) == 0 && st.PendMore == 0 { // every row below the cursor is handled
		st.Tip, st.Blocked = st.Cursor, false
	}
	return nil
}
