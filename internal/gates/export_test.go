package gates

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var FailedEvent = failedEvent

// Plan is the pure planner for unit tests (no transaction, nothing staged).
func (e *Service) Plan(ctx context.Context, q db.Querier, ch *Change) (*Outcome, error) {
	return e.plan(ctx, q, ch, true)
}

// WithStager replaces the staging step with a recorder.
func (e *Service) WithStager(f func(context.Context, db.Tx, *Change, *Outcome) error) *Service {
	e.stager = f
	return e
}
