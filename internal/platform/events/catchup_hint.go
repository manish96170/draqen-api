package events

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

type catchCtx struct{}

// hint decides, after a delivery was handled, whether the stream needs a catch-up, and calls OnCatchUp if so. It reads the durable tip (one primary-key
// read, bounded by a timeout): a delivery at or below the tip was verified already, one whose predecessor is the tip adds nothing to check, anything else is
// a gap or a late arrival and is signalled unless the back-off is running. The hint never decides whether a message is handled, and an error here is only a
// missed hint (a later delivery signals again). A delivery made by CatchUp itself raises nothing.
func (d *Dispatcher) hint(ctx context.Context, queue string, ws uuid.UUID, h *PosHint) {
	if h == nil || d.cfg.OnCatchUp == nil || ctx.Value(catchCtx{}) != nil {
		return
	}
	k := catchKey{queue, ws}
	var st catchState
	if err := d.bounded(ctx, func(c context.Context) error {
		cur, found, err := d.store.peek(c, k)
		if err == nil && !found {
			cur, err = bootState(), d.store.start(c, k)
		}
		st = cur
		return err
	}); err != nil {
		return
	}
	if !st.Tip.Less(h.Position) || (h.Prev != nil && h.Prev.Position == st.Tip) || d.cfg.Clock.Now().UnixMicro() < st.NextAt {
		return
	}
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, "consumer_catchup_needed_total", 1, obs.Dim{Key: "queue", Value: queue}, obs.Dim{Key: "reason", Value: ReasonGap})
	}
	d.cfg.OnCatchUp(ctx, CatchUpSignal{Queue: queue, Workspace: ws, Reason: ReasonGap})
}
