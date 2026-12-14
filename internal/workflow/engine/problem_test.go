package engine_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// F06 4.3 and 8.2: ToProblem maps ACL to 403 reason transition_acl, workflow denials to 422 validation_failed codes, a gate failure to the
// frozen gate_failed shape (M04 OPEN: the rest of the 4.3 body is not modelled by apperr).
func TestToProblem(t *testing.T) {
	if engine.ToProblem(&engine.ChangeDecision{Allowed: true}) != nil || engine.ToProblem(nil) != nil {
		t.Fatal("allowed decisions have no problem")
	}
	acl := engine.ToProblem(&engine.ChangeDecision{DenyReason: engine.DenyTransitionACL})
	if acl.Code != apperr.CodeForbidden || acl.Status != 403 || acl.Extensions["reason"] != "transition_acl" {
		t.Fatalf("%+v", acl)
	}
	for _, c := range []struct{ reason, path string }{
		{engine.DenyTransitionNotAllowed, "status_id"}, {engine.DenyStatusNotInWorkflow, "status_id"}, {engine.DenyNotEnabledInTeam, "issue_type_id"},
	} {
		p := engine.ToProblem(&engine.ChangeDecision{DenyReason: c.reason})
		if p.Code != apperr.CodeValidationFailed || p.Status != 422 || len(p.Fields) != 1 || p.Fields[0].Code != c.reason || p.Fields[0].Path != c.path {
			t.Fatalf("%s: %+v", c.reason, p)
		}
	}
	g := engine.ToProblem(&engine.ChangeDecision{Failures: []gates.GateFailure{{GateID: id("g"), GateType: "comment_required", Message: "say", Missing: []gates.Missing{{Field: "comment", Reason: "comment_missing"}}}}})
	gate, _ := g.Extensions["gate"].(map[string]any)
	if g.Code != apperr.CodeGateFailed || g.Status != 422 || gate["rule_id"] != id("g").String() {
		t.Fatalf("%+v", g)
	}
	if engine.ToProblem(&engine.ChangeDecision{}).Code != apperr.CodeInternal {
		t.Fatal("a refusal with no reason and no failure is an internal error, never a pass")
	}
}
