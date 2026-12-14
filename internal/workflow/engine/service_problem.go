package engine

import (
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// ToProblem maps a refused decision to the error the issue handler returns, or nil for an allowed one.
//
// OPEN (M04, owner decision pending): the gate_failed payload of F06 4.3 (extensions.gates[], failures[], transition, prompt, gate_id and
// gate_type) is not modelled by the frozen apperr package and must not be invented here, so a gate or requirement failure is mapped to the frozen
// shape only: apperr.Gate of the primary failure with the failing gate id in rule_id. The full body is built from ChangeDecision.Failures,
// CanOverride, From and To once M04 is decided; the Decision type already carries every field of 4.3.
func ToProblem(d *ChangeDecision) *apperr.Error {
	if d == nil || d.Allowed {
		return nil
	}
	switch d.DenyReason {
	case DenyTransitionACL:
		e := apperr.Forbidden(authz.Decision{})
		e.Extensions = map[string]any{"reason": "transition_acl"}
		return e
	case DenyStatusNotInWorkflow, DenyTransitionNotAllowed, DenyNotEnabledInTeam:
		path := "status_id"
		if d.DenyReason == DenyNotEnabledInTeam {
			path = "issue_type_id"
		}
		e := apperr.Validation(apperr.FieldError{Path: path, Code: d.DenyReason, Message: d.DenyReason})
		e.Status = http.StatusUnprocessableEntity // F06 4.3 says 422; the frozen code table says 400 (OPEN in the PR)
		return e
	}
	if len(d.Failures) == 0 {
		return apperr.New(apperr.CodeInternal, "")
	}
	f := d.Failures[0]
	miss := make([]apperr.Missing, len(f.Missing))
	for i, m := range f.Missing {
		miss[i] = apperr.Missing{Field: m.Field, Reason: m.Reason}
	}
	return apperr.Gate(apperr.GateInfo{RuleID: f.GateID, Message: f.Message, Missing: miss})
}
