package lifecycle

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Archive archives the workflow (RULE-30): refused with 409 workflow.in_use while a team_issue_types row or a live team default uses it. An
// archived workflow stays archived (the call is repeatable). Needs workflow.edit. Emits workflow.archived.
func (s *Service) Archive(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (View, error) {
	ws, row, err := s.lockedRow(ctx, tx, actor, wf)
	if err != nil {
		return View{}, err
	}
	if row.ArchivedAt == nil {
		n, err := s.d.Store.Bindings(ctx, tx, ws, wf)
		if err != nil {
			return View{}, err
		}
		if n > 0 {
			return View{}, inUse(n)
		}
		at := clock.From(ctx).Now().UTC()
		return s.flip(ctx, tx, ws, row, &at, "workflow.archived")
	}
	return s.view(ctx, tx, ws, wf, false)
}

// Restore brings an archived workflow back. The unique live name can refuse it (409). Needs workflow.edit. Emits workflow.restored.
func (s *Service) Restore(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (View, error) {
	ws, row, err := s.lockedRow(ctx, tx, actor, wf)
	if err != nil {
		return View{}, err
	}
	if row.ArchivedAt != nil {
		return s.flip(ctx, tx, ws, row, nil, "workflow.restored")
	}
	return s.view(ctx, tx, ws, wf, false)
}

func (s *Service) lockedRow(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (uuid.UUID, Row, error) {
	if err := s.d.Authz.Require(ctx, actor, "workflow.edit", authz.Scope{}, false); err != nil {
		return uuid.Nil, Row{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return uuid.Nil, Row{}, err
	}
	row, found, err := s.d.Store.Row(ctx, tx, ws, wf, true)
	if err != nil {
		return uuid.Nil, Row{}, err
	}
	if !found {
		return uuid.Nil, Row{}, apperr.NotFound("workflow")
	}
	return ws, row, nil
}

// flip writes archived_at, reads the answer, and only then stages the event: statements that read other tables come before the audit write
// (lock order of data-model/02 3.1).
func (s *Service) flip(ctx context.Context, tx db.Tx, ws uuid.UUID, row Row, at *time.Time, typ string) (View, error) {
	n, err := s.d.Store.SetArchived(ctx, tx, ws, row.ID, at)
	if err != nil {
		return View{}, apperr.Wrap(err)
	}
	v, err := s.view(ctx, tx, ws, row.ID, false)
	if err != nil {
		return View{}, err
	}
	ent := events.EntityRef{Type: "workflow", ID: row.ID, Version: &n}
	err = s.d.Emit.Emit(ctx, tx, events.Event{
		Type: typ, Entity: ent, Payload: map[string]any{"v": 1, "workflow_id": row.ID, "name": row.NameDefault},
		IdempotencyKey: events.IKVersion(row.ID, n),
		Change:         &events.ChangeSpec{EntityType: "workflow", Action: "update", Channels: []string{"ws"}},
		Audit:          &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "config"}},
	})
	return v, err
}
