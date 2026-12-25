package publish

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrRecomputeUnavailable is what UnavailableRecompute answers: no worker handles issues.recompute_status_category yet, so a publish that
// changes a status category fails closed instead of queueing a job nobody runs.
var ErrRecomputeUnavailable = errors.New("publish: the status category recompute job has no handler")

// UnavailableRecompute is the Recompute while the job handler of the issues module is missing: the publish rolls back whole.
type UnavailableRecompute struct{}

var _ Recompute = UnavailableRecompute{}

func (UnavailableRecompute) EnqueueRecompute(context.Context, db.Tx, uuid.UUID, []uuid.UUID) error {
	return unavailable(ErrRecomputeUnavailable)
}

// unavailable is the documented answer of a missing adapter: service_unavailable (503) with the standard problem body, no detail. The sentinel stays
// the cause, so errors.Is still finds it, and the router does not store a 5xx for replay.
func unavailable(cause error) error {
	e := apperr.New(apperr.CodeServiceUnavailable, "")
	e.Cause = cause
	return e
}
