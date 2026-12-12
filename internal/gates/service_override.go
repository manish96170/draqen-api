package gates

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Override rejection reasons of Outcome.OverrideRejected.
const (
	OverrideReasonInvalid = "reason_invalid"
	OverrideNotPermitted  = "not_permitted"
)

// validOverrideReason is RULE-23: 1..500 characters (a blank-only reason is no reason).
func validOverrideReason(o *Override) bool {
	n := utf8.RuneCountInString(o.Reason)
	return n >= 1 && n <= maxOverrideReasonRunes && strings.TrimSpace(o.Reason) != ""
}

// applyOverride settles a failed outcome (RULE-22, RULE-23). CanOverride feeds prompt.can_override. A non-interactive actor never overrides
// (Q10 reading: a rule, git or macro change fails); the ACL denial and workflow membership are decided before gates and never reach here.
func (e *Service) applyOverride(ctx context.Context, q db.Querier, ch *Change, out *Outcome, apply bool) error {
	if len(out.Failures) == 0 {
		return nil
	}
	if !e.interactive(ch) {
		return nil
	}
	can, err := e.policy.CanOverride(ctx, q, ch.Actor, ch.TeamID)
	if err != nil {
		return err
	}
	out.CanOverride = can
	if ch.Override == nil || !apply {
		return nil
	}
	switch {
	case !can:
		out.OverrideRejected = OverrideNotPermitted
	case !validOverrideReason(ch.Override):
		out.OverrideRejected = OverrideReasonInvalid
	default:
		for _, f := range out.Failures {
			out.Overridden = append(out.Overridden, f.GateID)
		}
		out.Failures = nil
	}
	return nil
}

func transition(ch *Change) map[string]any {
	var from any
	if ch.From != nil {
		from = *ch.From
	}
	return map[string]any{"from_status_id": from, "to_status_id": ch.To}
}
