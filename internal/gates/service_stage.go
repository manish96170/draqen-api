package gates

import (
	"context"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// stageOutcome writes the audit trail of the outcome in the issue transaction tx: gate.overridden (RULE-23), gate.bypassed for a system or
// importer bypass (RULE-18, RULE-24) and, for an importer bypass under a grant, one gate.bypass_recorded per gate; all with security audit rows.
// Only Service.Evaluate calls it. It does not emit gate.failed (detached, after rollback: EmitFailedDetached).
func stageOutcome(ctx context.Context, tx db.Tx, ch *Change, o *Outcome) error {
	if o == nil || (len(o.Overridden) == 0 && len(o.Bypassed) == 0) {
		return nil
	}
	if len(o.Overridden) > 0 {
		if err := o.stageOverridden(ctx, tx, ch); err != nil {
			return err
		}
	}
	if len(o.Bypassed) > 0 {
		if err := o.stageBypassed(ctx, tx, ch); err != nil {
			return err
		}
	}
	return nil
}

func (o *Outcome) typesOf(ids []uuid.UUID) []string {
	var ts []string
	for _, id := range ids {
		if t := o.types[id]; t != "" && !slices.Contains(ts, t) {
			ts = append(ts, t)
		}
	}
	return ts
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func issueEntity(ch *Change) events.EntityRef {
	return events.EntityRef{Type: "issue", ID: ch.IssueID, Key: ch.IssueKey}
}

func (o *Outcome) stageOverridden(ctx context.Context, tx db.Tx, ch *Change) error {
	ids, ent := idStrings(o.Overridden), issueEntity(ch)
	reason := ""
	if ch.Override != nil {
		reason = ch.Override.Reason
	}
	return events.From(tx).Emit(ctx, events.Event{
		Type: "gate.overridden", Entity: ent, Scope: events.Scope{IssueID: ch.IssueID, TeamID: ch.TeamID},
		Payload: map[string]any{
			"v": 1, "issue_id": ch.IssueID, "identifier": ch.IssueKey, "team_id": ch.TeamID, "issue_type_id": ch.IssueTypeID,
			"transition": transition(ch), "gate_ids": ids, "gate_types": o.typesOf(o.Overridden), "reason": reason,
			"via": ch.Via, "actor_type": string(ch.Actor.ActorType),
		},
		IdempotencyKey: events.IKSync(0, 1),
		Audit:          &events.AuditRow{Outcome: "success", Level: "security", Target: ent, Details: map[string]any{"via": ch.Via, "category": "security"}},
	})
}

// stageBypassed emits gate.bypassed per job and, for the importer under a grant, gate.bypass_recorded per gate and chunk (its key collapses the
// issues of one chunk; the importer owns the chunk count).
func (o *Outcome) stageBypassed(ctx context.Context, tx db.Tx, ch *Change) error {
	if ch.JobID == uuid.Nil {
		return ErrNoJob
	}
	job := events.EntityRef{Type: "job", ID: ch.JobID}
	audit := &events.AuditRow{Outcome: "success", Level: "security", Target: job, Details: map[string]any{"via": ch.Via, "category": "security"}}
	err := events.From(tx).Emit(ctx, events.Event{
		Type: "gate.bypassed", Entity: job, Scope: events.Scope{TeamID: ch.TeamID},
		Payload:        map[string]any{"v": 1, "job_id": ch.JobID, "gate_ids": idStrings(o.Bypassed), "issue_count": 1},
		IdempotencyKey: events.IKSync(0, 1), Audit: audit,
	})
	if err != nil || o.BypassGrant == uuid.Nil {
		return err
	}
	for _, g := range o.Bypassed {
		rec := events.Event{
			Type: "gate.bypass_recorded", Entity: job, Scope: events.Scope{TeamID: ch.TeamID},
			Payload:        map[string]any{"v": 1, "job_id": ch.JobID, "grant_id": o.BypassGrant, "gate_id": g, "team_id": ch.TeamID, "issue_count": 1},
			IdempotencyKey: ch.JobID.String() + ":" + g.String() + ":" + strconv.Itoa(ch.Chunk),
			Audit:          &events.AuditRow{Outcome: "success", Level: "security", Target: job, Details: map[string]any{"category": "security"}},
		}
		if err = events.From(tx).Emit(ctx, rec); err != nil {
			return err
		}
	}
	return nil
}
