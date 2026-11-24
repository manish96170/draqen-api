package usage

import (
	"context"
)

func (t *thresholds) send(ctx context.Context, c Crossing) {
	k := tkey{c.Workspace, c.Resource, c.Period, c.Kind}
	t.mu.Lock()
	_, ok := t.done[k]
	t.mu.Unlock()
	if ok {
		return
	}
	err := t.m.d.Notify.Crossed(ctx, c)
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil { // kept for the next flush, which retries without waiting for new usage
		if len(t.failed) < t.m.d.MaxKeys {
			t.failed[k] = c
		}
		t.m.count(ctx, "usage_threshold_failed", 1)
		return
	}
	if len(t.done) >= t.m.d.MaxKeys {
		t.done = map[tkey]struct{}{}
	}
	t.done[k] = struct{}{}
	delete(t.failed, k)
}

func (t *thresholds) retry(ctx context.Context) {
	if t.inTx {
		return
	}
	t.mu.Lock()
	reads := t.reads
	t.reads = map[tkey]Rule{}
	t.mu.Unlock()
	for k, rule := range reads {
		t.rule(ctx, k.ws, k.period, rule)
	}
	t.mu.Lock()
	pending := make([]Crossing, 0, len(t.failed))
	for _, c := range t.failed {
		pending = append(pending, c)
	}
	t.mu.Unlock()
	for _, c := range pending {
		t.send(ctx, c)
	}
}
