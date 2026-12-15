package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// apply writes the planned rows, queues the rebind job and stages the events, all in the caller's transaction (the epoch is bumped by Put).
// Nothing is written for an input that changes nothing; the team version moves with every write.
func (s *Service) apply(ctx context.Context, tx db.Tx, ws, team uuid.UUID, in Input, p plan) (uuid.UUID, error) {
	var job uuid.UUID
	for _, c := range p.changes {
		var err error
		if c.Old == nil {
			err = s.d.Store.Insert(ctx, tx, ws, team, c.Row)
		} else {
			err = s.d.Store.Update(ctx, tx, ws, team, c.Row)
		}
		if err != nil {
			return uuid.Nil, err
		}
		if c.Rebind != nil {
			if job, err = s.d.Rebinds.Enqueue(ctx, tx, *c.Rebind); err != nil {
				return uuid.Nil, err
			}
		}
	}
	for _, r := range p.off {
		r.Enabled = false
		if err := s.d.Store.Update(ctx, tx, ws, team, r); err != nil {
			return uuid.Nil, err
		}
	}
	if len(p.changes) == 0 && len(p.off) == 0 && in.DefaultWorkflowID == nil {
		return job, nil
	}
	return job, s.d.Store.Touch(ctx, tx, ws, team, in.DefaultWorkflowID)
}

// emitAll stages the events of the written rows, after every statement of the transaction.
func (s *Service) emitAll(ctx context.Context, tx db.Tx, team uuid.UUID, p plan) error {
	for _, c := range p.changes {
		if err := s.emitChange(ctx, tx, team, c); err != nil {
			return err
		}
	}
	for _, r := range p.off {
		if err := s.emitOff(ctx, tx, team, r.IssueTypeID); err != nil {
			return err
		}
	}
	return nil
}

func typeEntity(typ uuid.UUID) events.EntityRef { return events.EntityRef{Type: "issue_type", ID: typ} }

func (s *Service) emitOff(ctx context.Context, tx db.Tx, team, typ uuid.UUID) error {
	return s.d.Emit.Emit(ctx, tx, events.Event{
		Type: "issue_type.team_disabled", Entity: typeEntity(typ), Scope: events.Scope{TeamID: team},
		Payload:        map[string]any{"v": 1, "type_id": typ, "team_id": team},
		IdempotencyKey: typ.String() + ":" + team.String() + ":" + events.IKSync(0, 1),
		Audit:          audit("issue_type.team_disabled", typ),
	})
}

func audit(action string, typ uuid.UUID) *events.AuditRow {
	return &events.AuditRow{Action: action, Outcome: "success", Level: "log", Target: typeEntity(typ)}
}
