package audit

import (
	"context"
	"errors"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// Tick names (events.md section 6 style) of the two audit chain ticks. The job kinds `system.audit_seal` and `system.audit_seal_catchup` of
// migration 630 describe them in the registry; the scheduler fires them, the process that owns a scheduler passes Ticks to scheduler.New.
const (
	TickSeal    = "tick-audit-seal"
	TickCatchup = "tick-audit-catchup"
)

// Ticks returns the hourly tick (seal every workspace with unsealed rows, then write the anchors) and the nightly catch-up (a sealer allowed ten
// times the batches per workspace, then the anchors). Both are idempotent, as a scheduler tick must be: a replayed slot seals and anchors what is
// left. NOT WIRED: no binary builds a scheduler with these ticks yet (U23/U24, batch 8), so nothing runs them outside tests and the hourly
// cadence of 06 12.1 is not in force. TestEverySchedulerIsBuiltWithTheAuditTicks fails the day a file builds a scheduler without passing them.
func Ticks(s *Sealer, a *Anchorer) ([]scheduler.Tick, error) {
	if s == nil || a == nil {
		return nil, errors.New("audit: ticks need a sealer and an anchor writer")
	}
	catch := &Sealer{d: s.d, cfg: s.cfg}
	catch.cfg.MaxBatches = s.cfg.MaxBatches * 10
	run := func(seal *Sealer) func(context.Context, time.Time) error {
		return func(ctx context.Context, _ time.Time) error {
			_, serr := seal.Run(ctx)
			_, aerr := a.Run(ctx)
			return errors.Join(serr, aerr)
		}
	}
	return []scheduler.Tick{{Name: TickSeal, Cadence: time.Hour, Run: run(s)}, {Name: TickCatchup, Cadence: 24 * time.Hour, Run: run(catch)}}, nil
}
