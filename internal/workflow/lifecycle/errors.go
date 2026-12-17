package lifecycle

import (
	"errors"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// ProblemInUse is the Problem.code of RULE-30 (a custom code carries only [a-z0-9_], the dotted name rides in extensions.code).
const (
	CodeInUse    = "workflow.in_use"
	ProblemInUse = apperr.Code("workflow_in_use")
)

// ErrBadDeps: a constructor was given a nil required port.
var ErrBadDeps = errors.New("lifecycle: missing required dependency")

// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
var ErrNoWorkspace = errors.New("lifecycle: no workspace in the context")

// inUse is the 409 of RULE-30: a team_issue_types row or a team default still points at the workflow.
func inUse(n int) *apperr.Error {
	e := apperr.New(ProblemInUse, "workflow.error.in_use")
	e.Status = http.StatusConflict
	e.Message = "The workflow is still used by a team and cannot be archived."
	e.Extensions = map[string]any{"code": CodeInUse, "bindings": n}
	return e
}
