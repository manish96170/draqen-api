package rebind

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// announce makes the switch visible: it bumps the workflow epoch (lock-order step 1, so before any other row of its transaction) so the
// engine caches drop the old binding, and stages issue_type.team_updated. It runs after the transaction of the last batch (which switched
// the binding), always on the final pass, so a crash between the two is repaired by the retry: the bump is harmless to repeat and the event
// key carries the binding version, so a repeat is deduplicated.
func (j *Job) announce(ctx context.Context, run jobs.Run, p Payload) error {
	return j.DB.WithTx(ctx, db.TxOptions{Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) error {
		if err := j.Bump.Bump(ctx, tx, run.Workspace); err != nil {
			return err
		}
		b, _, err := j.Store.Switch(ctx, tx, run.Workspace, p.TeamID, p.IssueTypeID, p.FromWorkflowID, p.ToWorkflowID)
		if err != nil {
			return err
		}
		ent := events.EntityRef{Type: "issue_type", ID: p.IssueTypeID}
		return j.Emit.Emit(ctx, tx, events.Event{
			Type: "issue_type.team_updated", Entity: ent, Scope: events.Scope{TeamID: p.TeamID},
			Payload: map[string]any{"v": 1, "type_id": p.IssueTypeID, "team_id": p.TeamID, "workflow_id": p.ToWorkflowID,
				"default_template_id": b.DefaultTemplateID, "sla_policy_id": b.SLAPolicyID, "position": b.Position},
			UpdatedFrom:    map[string]any{"workflow_id": p.FromWorkflowID},
			IdempotencyKey: p.TeamID.String() + ":" + events.IKVersion(p.IssueTypeID, b.Version),
			Audit:          &events.AuditRow{Action: "issue_type.team_updated", Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"via": Via}},
		})
	})
}
