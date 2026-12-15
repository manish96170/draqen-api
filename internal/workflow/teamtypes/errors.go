package teamtypes

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// Problem codes of this unit (feature codes, open strings).
const (
	// CodeUnmappedIssues is the catalogue name (03 3.32). It rides in fields[].code and extensions.code: Problem.code admits only [a-z0-9_]
	// (router normalise) and a conflict without extensions.current loses its body (D-07), so the problem itself carries ProblemUnmapped.
	CodeUnmappedIssues  = "workflow.unmapped_issues"
	ProblemUnmapped     = apperr.Code("workflow_unmapped_issues")
	CodeRebindRunning   = "rebind_in_progress"
	CodeOneRebind       = "workflow.one_rebind_per_request"
	CodeWorkflowUnknown = "workflow.not_found"
	CodeTypeUnknown     = "issue_type.not_found"
)

// ErrBadDeps: a constructor was given a nil required port.
var ErrBadDeps = errors.New("teamtypes: missing required dependency")

// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
var ErrNoWorkspace = errors.New("teamtypes: no workspace in the context")

func field(path, code, msg string) *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
	e.Status = http.StatusUnprocessableEntity
	return e
}

// UnmappedProblem is the 409 workflow.unmapped_issues body of the contract (UnmappedProblem): extensions.required_mapping lists every status
// of the old workflow that still holds issues and the mapping does not cover.
func UnmappedProblem(missing []rebind.Missing) *apperr.Error {
	e := apperr.New(ProblemUnmapped, "workflow.error.unmapped_issues")
	e.Status = http.StatusConflict
	e.Message = "Issues sit in statuses that have no mapping to the new workflow."
	e.Fields = []apperr.FieldError{{Path: "status_mapping", Code: CodeUnmappedIssues, Message: e.Message}}
	rows := make([]map[string]any, len(missing))
	for i, m := range missing {
		rows[i] = map[string]any{"issue_type_id": m.IssueTypeID, "from_status_id": m.FromStatusID, "issue_count": m.IssueCount}
	}
	e.Extensions = map[string]any{"code": CodeUnmappedIssues, "required_mapping": rows}
	return e
}

func rebindRunning(typ uuid.UUID) *apperr.Error {
	e := apperr.New(apperr.Code(CodeRebindRunning), "workflow.error.rebind_in_progress")
	e.Status = http.StatusConflict
	e.Message = "The workflow of this issue type is being rebound."
	e.Extensions = map[string]any{"code": CodeRebindRunning, "issue_type_id": typ}
	return e
}

// ErrTeamNotFound: the team does not exist or is deleted.
var ErrTeamNotFound = errors.New("teamtypes: team not found")
