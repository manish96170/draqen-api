package events

import "context"

// settlePend rereads, by position, the unrelayed rows (at most maxGapRows) the pass under way has seen above its tip, at its start (a pass resumed by a later call, or
// one that keeps failing further on) and at its end (before the blockers are judged). A row relayed since is handled; when none is left and none was beyond the limit,
// every row up to the cursor is handled and the tip moves there. A row whose handler fails stays pending and fails the pass after its scan (r.pendErr): it never stops
// the scan. Like the abandoned positions it has a budget of its own (a quarter of the call, maxRecheckFeeds attempts per pass, a rotating start): a pending row that
// is not reached stays pending. A pass that saw more than the limit is never restarted: it keeps moving forward, ends behind them, and the expiry (one hour) records
// the first ones as abandoned positions and counts the rest as overflow.
func (d *Dispatcher) settlePend(ctx context.Context, r *catchRun, scope context.Context) error {
	st := &r.st
	n := len(st.Pend)
	if !st.Blocked || n == 0 || scope == nil {
		return nil
	}
	var rows []outbound
	if err := d.bounded(scope, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, st.Pend); return e }); err != nil {
		r.pendErr = err
		return nil
	}
	seen := map[Position]outbound{}
	for _, row := range rows {
		seen[row.pos] = row
	}
	off, last := st.PendOff%n, -1
	left := make([]bool, n)
	for i := 0; i < n; i++ {
		idx := (off + i) % n
		row, found := seen[st.Pend[idx]]
		switch {
		case !found: // gone
		case !row.relayed || !r.spend(scope):
			left[idx] = true
		default:
			if err := r.stopped(ctx); err != nil {
				return err
			}
			last = idx
			if err := d.feed(scope, r.k, row); err != nil {
				left[idx], r.pendErr = true, err
				r.startClock(d.cfg.Clock.Now())
				continue
			}
			r.n.Add(1)
		}
	}
	var kept []Position
	var keptIdx []int
	for i, p := range st.Pend {
		if left[i] {
			kept, keptIdx = append(kept, p), append(keptIdx, i)
		}
	}
	st.Pend, st.PendOff = kept, after(keptIdx, last, off, n)
	if len(kept) == 0 && st.PendMore == 0 { // every row below the cursor is handled, if they were read from the tip recently enough
		if st.Fresh {
			st.Tip, st.Blocked = st.Cursor, false
		} else { // this pass went on from a kept cursor: a row may have committed below it since, so start again at the tip
			st.Cursor, st.Blocked, st.FullAt, st.Pend = st.Tip, false, 0, nil
		}
	}
	return nil
}
