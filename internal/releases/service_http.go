package releases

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

// Atoms of the version operations (contract/planning-versions.yaml, F11 section 6).
const (
	atomVersionRead   = "version.read"
	atomVersionManage = "version.manage"
	atomReleaseRead   = "release.read"
	atomReleaseManage = "release.manage"
	paramID           = "id"
	entityVersion     = "version"
)

// Deps are the collaborators of the version handlers. Svc is the Service of this module; DB opens the tenant transactions and Gate decides atoms.
type Deps struct {
	DB   db.DB
	Gate authz.Authorizer
	Svc  Service
}

// DTO is the PlanningVersion of the contract.
type DTO struct {
	ID          uuid.UUID  `json:"id"`
	ScopeType   ScopeType  `json:"scope_type"`
	TeamID      *uuid.UUID `json:"team_id"`
	ProjectID   *uuid.UUID `json:"project_id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	State       State      `json:"state"`
	StartDate   *string    `json:"start_date"`
	ReleaseDate *string    `json:"release_date"`
	ReleasedAt  *time.Time `json:"released_at"`
	ProgressPct float64    `json:"progress_pct"`
	IssueCount  int        `json:"issue_count"`
	FixedCount  int        `json:"fixed_count"`
	DoneCount   int        `json:"done_count"`
	Unresolved  int        `json:"unresolved_count"`
	ReleaseID   *uuid.UUID `json:"release_id"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ArchivedAt  *time.Time `json:"archived_at"`
}

func dateStr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

// ToDTO maps a version row to the contract shape.
func ToDTO(v Version) DTO {
	c := v.Counters
	return DTO{ID: v.ID, ScopeType: v.ScopeType, TeamID: v.TeamID, ProjectID: v.ProjectID, Name: v.Name, Description: v.Description, State: v.State,
		StartDate: dateStr(v.StartDate), ReleaseDate: dateStr(v.ReleaseDate), ReleasedAt: v.ReleasedAt, ProgressPct: ProgressPct(c),
		IssueCount: c.Issues, FixedCount: c.Fixed, DoneCount: c.Done, Unresolved: c.Unresolved, ReleaseID: v.ReleaseID, Version: v.Version,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, ArchivedAt: v.ArchivedAt}
}

// ResultDTO is the PlanningVersionResult of the contract.
type ResultDTO struct {
	Success    bool  `json:"success"`
	Version    DTO   `json:"version"`
	LastSyncID int64 `json:"last_sync_id"`
}

func result(status int, r Result, sync int64) *router.Response {
	return &router.Response{Status: status, Body: ResultDTO{Success: true, Version: ToDTO(r.Version), LastSyncID: sync}}
}

func featureErr(code string, status int, msg string) *apperr.Error {
	e := apperr.New(apperr.Code(code), "")
	e.Status, e.Message = status, msg
	return e
}

// mapErr turns the module errors into the problems of the contract: the feature codes of RULE-22..24 and RULE-27, 404 and 409 with the
// stored row for a version conflict, validation problems for field errors.
func mapErr(err error) error {
	var ce *ConflictError
	var fe *FieldError
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.NotFound(entityVersion)
	case errors.As(err, &ce):
		return apperr.Conflict(ToDTO(ce.Current))
	case errors.As(err, &fe):
		return apperr.Validation(apperr.FieldError{Path: fe.Path, Code: fe.Code, Message: fe.Message})
	case errors.Is(err, ErrNameTaken):
		return featureErr("version_name_taken", http.StatusConflict, "A version with this name exists in the scope.")
	case errors.Is(err, ErrScopeMismatch):
		return featureErr("version_scope_mismatch", http.StatusUnprocessableEntity, "The issue is outside the scope of the version.")
	case errors.Is(err, ErrInvalidTransition):
		return featureErr("invalid_state_transition", http.StatusUnprocessableEntity, "The state change is not allowed.")
	case errors.Is(err, ErrReleasePublished):
		return featureErr("release_published", http.StatusConflict, "The version has a published release.")
	case errors.Is(err, ErrSyncedReadonly):
		return featureErr("synced_readonly", http.StatusConflict, "The state of a synced version follows its source.")
	case errors.Is(err, ErrScopeTarget):
		return apperr.Validation(apperr.FieldError{Path: "team_id", Code: "unknown_reference", Message: "The team or project does not exist."})
	case errors.Is(err, ErrNoCursorKey):
		return apperr.New(apperr.CodeServiceUnavailable, "")
	case errors.Is(err, ErrPageTooLarge):
		return apperr.Validation(apperr.FieldError{Path: "first", Code: "out_of_range", Message: "first is above the page cap."})
	case errors.Is(err, ErrBadCursor), errors.Is(err, ErrBadQuery):
		return apperr.Validation(apperr.FieldError{Path: "after", Code: "invalid", Message: "The page parameters are invalid."})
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

// scopeOfVersion is the authz scope of a version: its team or its project; a workspace version has the workspace scope.
func scopeOfVersion(v Version) authz.Scope {
	sc := authz.Scope{}
	if v.TeamID != nil {
		sc.TeamID = *v.TeamID
	}
	if v.ProjectID != nil {
		sc.ProjectID = *v.ProjectID
	}
	return sc
}

// syncReader returns a reader of the sync id of tx; call it after the transaction committed (0 when the transaction staged no event).
func syncReader(tx db.Tx) func() int64 { return func() int64 { return SyncOf(tx) } }
