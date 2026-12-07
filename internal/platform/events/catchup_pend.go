package events

import "context"

// settlePend is the start of a pass that resumes one an earlier call left behind, with an unrelayed row under its cursor. A pass that keeps failing further on never
// reaches its end, so the end-of-pass reread would never come: the unrelayed rows it saw are read again here, by position, and the ones relayed since are handled. When
// none is left, every row up to the cursor is handled and the tip moves there. A pass that saw too many of them is simply restarted at the tip.
func (d *Dispatcher) settlePend(ctx context.Context, r *catchRun) error {
	st := &r.st
	if !st.Blocked {
		return nil
	}
	if st.PendMore > 0 || len(st.Pend) == 0 {
		st.Cursor, st.Blocked, st.Pend, st.PendMore = st.Tip, false, nil, 0
		return nil
	}
	var rows []outbound
	if err := d.bounded(ctx, func(c context.Context) (e error) { rows, e = d.store.recheck(c, r.k, st.Pend); return e }); err != nil {
		return err
	}
	open := map[Position]bool{}
	var firstErr error
	for _, row := range rows {
		if !row.relayed {
			open[row.pos] = true
			continue
		}
		if err := r.stopped(ctx); err != nil {
			return err
		}
		if err := d.feed(ctx, r.k, row); err != nil {
			open[row.pos], firstErr = true, err // its handler fails: it stays, the pass fails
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
	if len(left) == 0 && firstErr == nil { // every row below the cursor is handled
		st.Tip, st.Blocked = st.Cursor, false
	}
	return firstErr
}
