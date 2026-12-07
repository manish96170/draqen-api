package events

// lateCommit makes a row commit below a position a pass has gone past while the tip was held back by a blocker (which the commit order says cannot happen in a workspace,
// and is not proven for the instance stream). It happens between passes (the cursor is at the tip): the next pass starts at the tip and must find the row. The check of the
// tip waives the row until then.
func (m *model) lateCommit() {
	w := m.w
	st := w.state()
	if st.Blocked || st.Cursor != st.Tip || m.r.Intn(3) != 0 {
		return
	}
	for _, r := range m.stream() {
		n := r.n - 1 - m.r.Intn(3)
		if w.rows[n] == nil && st.Tip.Less(pos(n)) && st.Tip.Less(pos(r.n)) {
			w.add(n, true).late = true
			return
		}
	}
}

// addRows commits a few rows in position order, some unrelayed, some of another queue, some with a failing handler (in streaks longer than the five that end a pass).
func (m *model) addRows() {
	w := m.w
	for i := m.r.Intn(6); i >= 0; i-- {
		m.next += 4 * (1 + m.r.Intn(3)) // (spaced out so that late commits fit between rows)
		_ = 0                           // holes in the position counter; positions are allocated in commit order, so a row never appears below an older one
		row := w.add(m.next, m.r.Intn(3) > 0)
		row.other, row.bad = m.r.Intn(4) == 0, m.r.Intn(12) == 0
		if m.run > 0 { // a long failing streak: more consecutive failures than the five that end a pass
			row.bad, m.run = true, m.run-1
		} else if m.r.Intn(15) == 0 {
			m.run = 6
		}
	}
}
