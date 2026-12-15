package publish

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Epochs: publishing a workflow bumps the workflow epoch only (the engine bumps it before Apply, config_epochs being lock-order step 1).
func (*Domain) Epochs(config.Subject) []string { return []string{"workflow"} }

// Apply runs in the publish transaction (F06 8.4). Steps: lock the rows, re-read the live document under the lock, diff it against the draft,
// write statuses, transitions, ACL and gates, write the SLA toggles through the port, enqueue the category recompute, then stage the events. Any
// error returns to the engine, which returns it to the caller: the transaction rolls back and nothing of the publish stays.
func (d *Domain) Apply(ctx context.Context, tx db.Tx, u *events.Unit, ws uuid.UUID, s config.Subject, _, raw json.RawMessage) (config.Applied, error) {
	return d.apply(ctx, tx, u, ws, s, raw)
}

func (d *Domain) apply(ctx context.Context, tx db.Tx, u events.Emitter, ws uuid.UUID, s config.Subject, raw json.RawMessage) (config.Applied, error) {
	next, err := draft.Decode(raw)
	if err != nil {
		return config.Applied{}, apperr.Validation(apperr.FieldError{Path: "/document", Code: CodeDocInvalid, Message: "validation." + CodeDocInvalid})
	}
	if err := d.Store.Lock(ctx, tx, ws, s.ID); err != nil {
		return config.Applied{}, err
	}
	live, info, err := d.live(ctx, tx, ws, s.ID)
	if err != nil {
		return config.Applied{}, err
	}
	if info.Archived {
		return config.Applied{}, apperr.Validation(apperr.FieldError{Path: "/workflow", Code: CodeArchived, Message: "validation." + CodeArchived})
	}
	plan, err := d.plan(ctx, tx, ws, s.ID, live, next)
	if err != nil {
		return config.Applied{}, err
	}
	pv, err := d.Store.Write(ctx, tx, ws, plan)
	if err != nil {
		return config.Applied{}, err
	}
	plan.Version = pv
	for _, c := range plan.Pauses {
		if err := d.SLA.ApplyPause(ctx, tx, c, SLASource); err != nil {
			return config.Applied{}, fmt.Errorf("publish: SLA write-through of status %s: %w", c.StatusID, err)
		}
	}
	if len(plan.CategoryChanged) > 0 {
		if err := d.Recompute.EnqueueRecompute(ctx, tx, s.ID, plan.CategoryChanged); err != nil {
			return config.Applied{}, fmt.Errorf("publish: enqueue category recompute: %w", err)
		}
	}
	if err := emit(ctx, u, plan); err != nil {
		return config.Applied{}, err
	}
	return config.Applied{Epochs: []string{"workflow"}}, nil
}

// plan diffs the live document against the draft and refuses what RULE-5, 31 and 58 refuse, so Apply is also safe to call without Validate.
func (d *Domain) plan(ctx context.Context, q db.Querier, ws, wf uuid.UUID, live, next draft.Doc) (Plan, error) {
	have := map[uuid.UUID]bool{}
	for _, s := range next.Statuses {
		have[s.ID] = true
	}
	for _, s := range live.Statuses {
		if !have[s.ID] {
			e := apperr.Validation(apperr.FieldError{Path: "/statuses/" + s.ID.String(), Code: draft.CodeRemoveNeedsPlan, Message: "validation." + draft.CodeRemoveNeedsPlan})
			e.Cause = ErrRemovalNeedsPlan
			return Plan{}, e
		}
	}
	rev, err := Classify(ctx, q, d.Store, ws, wf, live, next)
	if err != nil {
		return Plan{}, err
	}
	if len(rev.Blocked) > 0 {
		return Plan{}, restoreError(rev.Blocked)
	}
	p := Diff(wf, live, next)
	p.split(rev)
	return p, nil
}
