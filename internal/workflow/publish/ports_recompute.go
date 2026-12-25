package publish

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrRecomputeUnavailable is what UnavailableRecompute answers: no worker handles issues.recompute_status_category yet, so a publish that
// changes a status category fails closed instead of queueing a job nobody runs.
var ErrRecomputeUnavailable = errors.New("publish: the status category recompute job has no handler")

// UnavailableRecompute is the Recompute while the job handler of the issues module is missing: the publish rolls back whole.
type UnavailableRecompute struct{}

var _ Recompute = UnavailableRecompute{}

func (UnavailableRecompute) EnqueueRecompute(context.Context, db.Tx, uuid.UUID, []uuid.UUID) error {
	return ErrRecomputeUnavailable
}
