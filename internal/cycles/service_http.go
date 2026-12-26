package cycles

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

const (
	paramID        = "id"
	notFoundEntity = "cycle"
)

// Deps are the collaborators of the cycle handlers. Svc is the Service of this module; DB opens the tenant transactions and Gate decides atoms.
type Deps struct {
	DB   db.DB
	Gate authz.Authorizer
	Svc  Service
}

func featureErr(code string, status int, msg string) *apperr.Error {
	e := apperr.New(apperr.Code(code), "")
	e.Status, e.Message = status, msg
	return e
}

func overlapProblem(oe *OverlapError) *apperr.Error {
	e := featureErr("cycle_overlap", http.StatusConflict, "The cycle overlaps another cycle of the team, cooldown included.")
	if oe != nil && oe.ConflictingID != uuid.Nil {
		e.Extensions = map[string]any{"conflicting_cycle_id": oe.ConflictingID}
	}
	return e
}

// mapErr turns the module errors into the problems of the contract: the feature codes of RULE-1 to RULE-5, 404, 409 with the stored row for a
// version conflict, validation problems for field errors and 503 for a store without its cursor key.
func mapErr(err error) error {
	var ce *ConflictError
	var fe *FieldError
	var oe *OverlapError
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.NotFound(notFoundEntity)
	case errors.As(err, &ce):
		return apperr.Conflict(ToDTO(ce.Current))
	case errors.As(err, &fe):
		return apperr.Validation(apperr.FieldError{Path: fe.Path, Code: fe.Code, Message: fe.Message})
	case errors.As(err, &oe):
		return overlapProblem(oe)
	case errors.Is(err, ErrOverlap):
		return overlapProblem(nil)
	case errors.Is(err, ErrDisabled):
		return featureErr("cycles_disabled", http.StatusConflict, "Cycles are not enabled for the team.")
	case errors.Is(err, ErrStarted):
		return featureErr("cycle_started", http.StatusConflict, "The cycle has started and cannot be deleted.")
	case errors.Is(err, ErrHasIssues):
		return featureErr("cycle_has_issues", http.StatusConflict, "The cycle holds issues and cannot be deleted.")
	case errors.Is(err, ErrTeamTarget):
		return apperr.Validation(apperr.FieldError{Path: "team_id", Code: "unknown_reference", Message: "The team does not exist."})
	case errors.Is(err, ErrCompleted), errors.Is(err, ErrNotStarted):
		return apperr.Conflict(nil)
	case errors.Is(err, ErrCapacityDisabled):
		return featureErr("capacity_disabled", http.StatusConflict, "Capacity is not enabled for the team.")
	case errors.Is(err, ErrNoMover), errors.Is(err, ErrNoCapacity):
		return apperr.New(apperr.CodeServiceUnavailable, "")
	case errors.Is(err, ErrNumberTaken):
		return apperr.Conflict(nil)
	case errors.Is(err, ErrPageTooLarge):
		return apperr.Validation(apperr.FieldError{Path: "first", Code: "out_of_range", Message: "first is above the page cap."})
	case errors.Is(err, ErrBadCursor), errors.Is(err, ErrBadQuery):
		return apperr.Validation(apperr.FieldError{Path: "after", Code: "invalid", Message: "The page parameters are invalid."})
	case errors.Is(err, ErrPolicyUnavailable), errors.Is(err, ErrNoCursorKey):
		return apperr.New(apperr.CodeServiceUnavailable, "")
	}
	return err
}

func idParam(r *router.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.Params[paramID])
	if err != nil {
		return uuid.Nil, apperr.Validation(apperr.FieldError{Path: paramID, Code: "invalid_uuid", Message: "Not a valid id."})
	}
	return id, nil
}

// syncReader returns a reader of the sync id of tx; call it after the transaction committed (0 when the transaction staged no event).
func syncReader(tx db.Tx) func() int64 { return func() int64 { return SyncOf(tx) } }

func tsPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
