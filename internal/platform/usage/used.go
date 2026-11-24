package usage

import (
	"context"
	"fmt"
	"math"

	"github.com/google/uuid"
)

// Used is UsedChecked for callers that cannot take an error: unknown usage is reported as exhausted (MaxInt64), never as zero, so a
// limit check that reads it fails closed while storage is unavailable.
func (m *Buffered) Used(ctx context.Context, ws uuid.UUID, metric, dim string) int64 {
	v, err := m.UsedChecked(ctx, ws, metric, dim)
	if err != nil {
		return math.MaxInt64
	}
	return v
}

// UsedChecked is the cached stored total (30 s, dropped on every flush) plus the unflushed buffer. A storage error is returned,
// never turned into zero or a stale value. A gauge carries over from the latest of the previous 12 periods when this month has none.
func (m *Buffered) UsedChecked(ctx context.Context, ws uuid.UUID, metric, dim string) (int64, error) {
	k, ok := m.key(ws, metric, dim, metricKinds[metric])
	if !ok {
		return 0, nil
	}
	settled := false
	if m.unresolved.Load() {
		var err error
		if settled, err = m.reconcile(ctx, ws); err != nil {
			return 0, fmt.Errorf("usage: a flush is unresolved, the total is unknown: %w", err)
		}
	}
	base, err := m.reads.get(ctx, k, m.d.Clock.Now(), func() (int64, error) { return m.stored(ctx, k) })
	if err != nil {
		return 0, err
	}
	if v, gauge, found := m.buf.read(k, settled); found {
		if gauge {
			return v, nil
		}
		return satAdd(base, v), nil
	}
	return base, nil
}

func (m *Buffered) stored(ctx context.Context, k cellKey) (int64, error) {
	v, err := m.d.Sink.Total(ctx, k.ws, k.period, k.metric, k.dim)
	if err != nil || v != 0 || !metricKinds[k.metric] {
		return v, err
	}
	for i := 1; i <= 12; i++ {
		if v, err = m.d.Sink.Total(ctx, k.ws, k.period.AddDate(0, -i, 0), k.metric, k.dim); err != nil || v != 0 {
			return v, err
		}
	}
	return 0, nil
}
