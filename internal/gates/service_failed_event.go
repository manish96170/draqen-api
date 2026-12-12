package gates

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// failedWindowSeconds is the RULE-25 rate window: one gate.failed per (issue, gate, actor) per 10 s.
const failedWindowSeconds = 10

// EmitFailedDetached emits gate.failed in its own short transaction after the issue transaction rolled back (RULE-25, F00-U40 EmitDetached).
// It is best effort: the 422 is already decided, so the caller logs the returned error and goes on. The key carries the 10 s window, so retry
// storms of a drag collapse into one event; a create has no issue yet and emits nothing. ctx must carry the actor of the request.
func EmitFailedDetached(ctx context.Context, d db.DB, ch *Change, out *Outcome) error {
	ev, ok := failedEvent(ctx, ch, out)
	if !ok {
		return nil
	}
	return events.EmitDetached(ctx, d, ev)
}

// failedEvent builds the gate.failed event; false when there is nothing to emit.
func failedEvent(ctx context.Context, ch *Change, out *Outcome) (events.Event, bool) {
	if out == nil || len(out.Failures) == 0 || ch.IssueID == uuid.Nil {
		return events.Event{}, false
	}
	prim := primary(out.Failures)
	bucket := clock.From(ctx).Now().Unix() / failedWindowSeconds
	ent := events.EntityRef{Type: "issue", ID: ch.IssueID, Key: ch.IssueKey}
	return events.Event{
		Type: "gate.failed", Entity: ent, Scope: events.Scope{IssueID: ch.IssueID, TeamID: ch.TeamID},
		Payload: map[string]any{
			"v": 1, "issue_id": ch.IssueID, "identifier": ch.IssueKey, "team_id": ch.TeamID, "issue_type_id": ch.IssueTypeID,
			"transition": transition(ch), "gate_id": prim.GateID, "gate_type": prim.GateType, "missing": prim.Missing,
			"gates": gateRefs(out.Failures), "via": ch.Via, "prompt_issued": !out.NonInteractive,
		},
		IdempotencyKey: fmt.Sprintf("%s:%s:%s:%d", ch.IssueID, prim.GateID, ch.Actor.ActorID, bucket),
	}, true
}

// primary is the first failure; Evaluate returns them ordered by position then id (X8).
func primary(f []GateFailure) GateFailure { return f[0] }

func gateRefs(f []GateFailure) []map[string]any {
	refs := make([]map[string]any, len(f))
	for i, x := range f {
		refs[i] = map[string]any{"gate_id": x.GateID, "gate_type": x.GateType}
	}
	return refs
}

// Reporter is what the write path runs after it rolled back a failed gate.
type Reporter struct {
	DB     db.DB
	RunLog RunLog
}

// AfterRollback emits gate.failed detached and, for a rule, git or macro run, records the failure on its run log (Q10). Both are best effort and
// independent: the first error is returned after both ran.
func (r Reporter) AfterRollback(ctx context.Context, ch *Change, out *Outcome) error {
	var first error
	if r.DB != nil {
		first = EmitFailedDetached(ctx, r.DB, ch, out)
	}
	if out != nil && len(out.Failures) > 0 && ch.Run != nil && r.RunLog != nil && slices.Contains(nonInteractiveVia, ch.Via) {
		if err := r.RunLog.RecordGateFailure(ctx, *ch.Run, ch.Via, out.Failures); err != nil && first == nil {
			first = err
		}
	}
	return first
}
