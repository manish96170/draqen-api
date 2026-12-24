package fields

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Archive is archiveField (RULE-45): the definition and its values stay, the resolver drops the field from forms, filters and columns. It is
// blocked with 409 field_locked while a convert or backfill job holds the field. Archiving an archived field changes nothing (the epoch bump comes first, lock order step 1, and only makes caches recompute).
func (s *Service) Archive(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID) (Def, error) {
	return s.flip(ctx, tx, actor, id, true)
}

// Restore is restoreField. It counts against the 200-field limit again (the trigger and the check here share the per-workspace lock).
func (s *Service) Restore(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID) (Def, error) {
	return s.flip(ctx, tx, actor, id, false)
}

func (s *Service) flip(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID, archive bool) (Def, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Def{}, err
	}
	if err = s.d.Authz.Require(ctx, actor, AtomManage, authz.Scope{}, true); err != nil {
		return Def{}, err
	}
	if err = s.d.Bump.Bump(ctx, tx, ws); err != nil {
		return Def{}, err
	}
	d, err := s.d.Store.Get(ctx, tx, ws, id, true)
	if err != nil {
		return Def{}, orNotFound(err)
	}
	if d.Archived == archive {
		return d, nil
	}
	if archive {
		j, err := s.d.Store.LockingJob(ctx, tx, ws, id)
		if err != nil {
			return Def{}, err
		}
		if j != nil {
			return Def{}, locked()
		}
	} else if err = s.restoreRoom(ctx, tx, ws); err != nil {
		return Def{}, err
	}
	if err = s.d.Store.SetArchived(ctx, tx, ws, id, archive); err != nil {
		return Def{}, err
	}
	d.Archived, d.Version, d.UpdatedAt = archive, d.Version+1, clock.From(ctx).Now()
	if err = s.d.Store.Update(ctx, tx, ws, d); err != nil {
		return Def{}, err
	}
	typ := "field.restored"
	if archive {
		typ = "field.archived"
	}
	return d, s.stage(ctx, tx, typ, d, nil)
}

func (s *Service) restoreRoom(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	n, err := s.d.Store.CountLive(ctx, tx, ws)
	if err != nil {
		return err
	}
	if n >= MaxPerWS {
		return invalid("id", "too_many_items", "A workspace has at most 200 active custom fields.")
	}
	return s.d.Limits.CheckLimit(ctx, ws, LimitKey, int64(n), 1)
}

// stage emits the field event with its audit row. The payload carries ids and keys only, never a type_config value.
func (s *Service) stage(ctx context.Context, tx db.Tx, typ string, d Def, from map[string]any) error {
	ent := events.EntityRef{Type: "field", ID: *d.ID, Key: d.Key}
	return s.d.Emit.Emit(ctx, tx, events.Event{
		Type: typ, Entity: ent,
		Payload:        map[string]any{"v": 1, "field_id": *d.ID, "key": d.Key, "type": d.Type, "kind": kindOf(d)},
		UpdatedFrom:    from,
		IdempotencyKey: events.IKVersion(*d.ID, d.Version),
		Audit:          &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: ent},
	})
}
