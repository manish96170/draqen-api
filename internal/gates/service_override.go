package gates

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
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
func (e *Service) applyOverride(ctx context.Context, q db.Querier, ch *Change, out *Outcome) error {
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
	if ch.Override == nil {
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

// EmitOverridden stages gate.overridden with its security audit row in the issue transaction (RULE-23). The reason is event payload; the audit
// row carries ids and enums only (06 12.2).
func EmitOverridden(ctx context.Context, tx db.Tx, ch *Change, gateTypes []string, out *Outcome) error {
	if len(out.Overridden) == 0 || ch.Override == nil {
		return nil
	}
	ids := make([]string, len(out.Overridden))
	for i, id := range out.Overridden {
		ids[i] = id.String()
	}
	ent := events.EntityRef{Type: "issue", ID: ch.IssueID, Key: ch.IssueKey}
	return events.From(tx).Emit(ctx, events.Event{
		Type: "gate.overridden", Entity: ent, Scope: events.Scope{IssueID: ch.IssueID, TeamID: ch.TeamID},
		Payload: map[string]any{
			"v": 1, "issue_id": ch.IssueID, "identifier": ch.IssueKey, "team_id": ch.TeamID, "issue_type_id": ch.IssueTypeID,
			"transition": transition(ch), "gate_ids": ids, "gate_types": gateTypes, "reason": ch.Override.Reason,
			"via": ch.Via, "actor_type": string(ch.Actor.ActorType),
		},
		IdempotencyKey: events.IKSync(0, 1),
		Audit:          &events.AuditRow{Outcome: "success", Level: "security", Target: ent, Details: map[string]any{"via": ch.Via, "gate_count": len(ids)}},
	})
}

func transition(ch *Change) map[string]any {
	var from any
	if ch.From != nil {
		from = *ch.From
	}
	return map[string]any{"from_status_id": from, "to_status_id": ch.To}
}
