package gates

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// unionRequirements is RULE-21: the field-config requirements (F06b fieldcfg.Missing) join the gate failures. A field a gate already reports is
// not repeated (dedupe by field); what remains becomes one failure of the pseudo gate (zero id, type field_requirement) after the real gates, so
// the primary gate stays the first real one by position. Requirement failures are overridable like gates, never bypassed by ACL.
func (e *Service) unionRequirements(ctx context.Context, q db.Querier, ch *Change, out *Outcome) error {
	if e.reqs == nil {
		return nil
	}
	miss, err := e.reqs.Missing(ctx, q, ch)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range out.Failures {
		for _, m := range f.Missing {
			seen[m.Field] = true
		}
	}
	var rest []Missing
	for _, m := range miss {
		if !seen[m.Field] {
			seen[m.Field] = true
			rest = append(rest, m)
		}
	}
	if len(rest) == 0 {
		return nil
	}
	out.Failures = append(out.Failures, GateFailure{GateID: uuid.Nil, GateType: RequirementGateType, Message: "gate." + RequirementGateType + ".default", Missing: rest})
	out.RequirementFailed = true
	return nil
}
