package events

import "context"

// settlePend rereads, by position, the unrelayed rows (at most maxGapRows) the pass under way has seen above its tip, at its start (a pass resumed by a later call, or
// one that keeps failing further on) and at its end (before the blockers are judged). A row relayed since is handled. Its budget is half of the pass's recheck scope and five
// Deliver attempts for the start and the end together (the end uses what is left of the scope: it never runs past the pass's recheck deadline), starting where the
// last pass stopped; a row that is not reached stays pending. A row whose handler fails stays pending and fails the pass after its scan (r.pendErr): it never stops the
// scan. It reports whether it settled the LAST blocker (nothing pending, nothing beyond the limit): the tip does not move to the cursor, the rows below it were read before
// the blockers were handled and a row may have committed below it since; the pass starts again at the tip (the cursor is reset), and at the end of a pass that is the
// caller's cue to ask for a rescan. A pass that saw more than the limit is never restarted: it keeps moving forward, ends behind them, and the expiry (one hour) records
// the first ones as abandoned positions and counts the rest as overflow.
func (d *Dispatcher) settlePend(ctx context.Context, r *catchRun, end bool) (cleared bool, err error) {
	st := &r.st
	n := len(st.Pend)
	if !st.Blocked || n == 0 {
		return false, nil
	}
	scope, cancel := r.parent, context.CancelFunc(func() {})
	if !end {
		scope, cancel = r.family(ctx, false)
	} else if r.parent == nil { // the end of a probe pass: nothing left to spend
		return false, nil
	}
	defer cancel()
	if scope == nil {
		return false, nil
	}
	var rows []outbound
	if err := d.bounded(scope, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, st.Pend); return e }); err != nil {
		r.pendErr = err
		return false, nil
	}
	r.probeOK = r.probeOK || r.probe == probePend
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
		case !row.relayed || !spend(scope, &r.pendFeeds):
			left[idx] = true
		default:
			if err := r.stopped(ctx); err != nil {
				return false, err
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
	kept, keptIdx := keep(st.Pend, left)
	st.Pend, st.PendOff = kept, after(keptIdx, last, off, n)
	if len(kept) == 0 && st.PendMore == 0 { // the last blocker is settled: rescan from the tip
		st.Cursor, st.Blocked, st.Pend = st.Tip, false, nil
		return true, nil
	}
	return false, nil
}

// keep is the pending rows that stay, with their places in the list.
func keep(pend []Position, left []bool) (kept []Position, idx []int) {
	for i, p := range pend {
		if left[i] {
			kept, idx = append(kept, p), append(idx, i)
		}
	}
	return kept, idx
}
