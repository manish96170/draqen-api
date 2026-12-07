package events

import "fmt"

// healthyHandled: with the failing handlers still down, every relayed row that is not one of them is handled (the failing rows do not hold the stream back), except the
// rows beyond the overflow bound, whose number never exceeds the overflow counter.
func (m *model) healthyHandled() {
	w := m.w
	w.mu.Lock()
	defer w.mu.Unlock()
	lost, which := 0, ""
	for _, r := range m.stream() {
		if !r.bad && w.effects[r.id] == 0 {
			lost, which = lost+1, which+fmt.Sprintf(" %d(late=%v)", r.n, r.late)
		}
	}
	if over := int(w.m.get("consumer_catchup_abandoned_overflow_total")); lost > over {
		m.t.Fatalf("seed %d: %d healthy rows behind failing ones were not handled, %d counted as overflow:%s state %+v", m.seed, lost, over, which, w.states[w.key()])
	}
}
