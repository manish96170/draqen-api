package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const maxTries = 5

// loop fires the current cadence slot of one tick. A slot is complete when the leader step returned without error (it ran, ran before, or
// the slot is committed); an error is retried with a bounded backoff inside the slot. Missed slots of a stopped process are not
// replayed: ticks sweep due rows.
func (s *Scheduler) loop(ctx context.Context, t Tick) {
	var cur, retryAt time.Time
	tries, pending := 0, false
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		now := clock.From(ctx).Now()
		if slot := slotOf(t, now); slot.After(cur) {
			cur, tries, pending, retryAt = slot, 0, true, time.Time{}
		}
		if pending && !now.Before(retryAt) {
			if _, err := s.lead(ctx, t, cur); err == nil {
				pending = false
			} else if errors.Is(err, ErrLeaderBusy) {
				retryAt = now.Add(s.poll) // until the leader commits (then the slot is done) or the next slot supersedes it
			} else if tries++; tries >= maxTries {
				pending = false
				slog.ErrorContext(ctx, "scheduler: tick gave up on slot", "tick", t.Name, "err_type", fmt.Sprintf("%T", err))
			} else {
				retryAt = now.Add(min(s.poll<<tries, t.Cadence/2))
				slog.WarnContext(ctx, "scheduler: tick failed", "tick", t.Name, "err_type", fmt.Sprintf("%T", err))
			}
		}
		timer.Reset(min(s.poll, t.Cadence))
	}
}
