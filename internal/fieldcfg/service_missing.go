package fieldcfg

import (
	"context"
	"errors"
	"slices"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Missing is the server-side requirement check (F06 8.6, RULE-15/21): for every non-archived field whose requirement is active for the write and
// whose After value is empty it reports Missing{Field, Reason:"required"}, in Effective order. Active: create = on_create or always, plus
// on_transition when the new status matches; update = always, plus on_transition when the status changes to a match. A field a PATCH did not
// clear is still reported without Before (OPEN). Exemptions do not exist at launch.
func (s *Service) Missing(ctx context.Context, q db.Querier, in RequirementInput) ([]gates.Missing, error) {
	if s.Reader == nil {
		return nil, errors.New("fieldcfg: no value reader")
	}
	e, err := s.Effective(ctx, q, in.Workspace, in.TeamID, in.IssueTypeID)
	if err != nil {
		return nil, err
	}
	kr := e.KeyResolver()
	in.Changed = resolveChanged(ctx, kr, in.Changed)
	s = s.withIDFallback(e.Defs)
	var out []gates.Missing
	for i := range e.Items {
		r := &e.Items[i]
		if r.Archived || !active(r, in) {
			continue
		}
		empty, err := s.emptyIn(in.After, r.Field)
		if err != nil {
			return nil, err
		}
		if empty && !s.legacyEmpty(in, r) {
			out = append(out, gates.Missing{Field: r.Field, Reason: ReasonRequired})
		}
	}
	return out, nil
}

// ReasonRequired is the Missing.Reason of an empty required field.
const ReasonRequired = "required"

func active(r *Resolved, in RequirementInput) bool {
	switch r.RequiredMode {
	case RequiredAlways:
		return true
	case RequiredOnCreate:
		return in.Create
	case RequiredOnTransition:
		return (in.Create || in.StatusChanged) && matchesTarget(r, in)
	}
	return false
}

func matchesTarget(r *Resolved, in RequirementInput) bool {
	return slices.Contains(r.RequiredStatusIDs, in.StatusID) || (in.StatusCategory != "" && slices.Contains(r.RequiredStatusCategories, in.StatusCategory))
}

// legacyEmpty is true for an update of an always field that is empty after the write, was empty before and is not in the explicit Changed set:
// a legacy value the PATCH did not touch (new writes only). Before or Changed nil means unknown state and the check stays strict.
func (s *Service) legacyEmpty(in RequirementInput, r *Resolved) bool {
	if in.Before == nil || in.Changed == nil || in.Create || r.RequiredMode != RequiredAlways || slices.Contains(NormalizeKeys(in.Changed), r.Field) {
		return false
	}
	empty, err := s.emptyIn(in.Before, r.Field)
	return err == nil && empty
}
