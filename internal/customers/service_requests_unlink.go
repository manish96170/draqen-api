package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/events"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// UnlinkRequest is unlinkRequestFromIssue: the same decisions and locks; a link that is not there is a 200 with no event.
func (s *Service) UnlinkRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID, ref string) (out LinkResult, err error) {
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("issue_id", "invalid", "A uuid or an identifier.")
	}
	write := s.newID()
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		r, info, err := s.lockedLink(ctx, tx, actor, ws, id, ref)
		if err != nil {
			return err
		}
		gone, err := s.store.LinkRemove(ctx, tx, ws, r.ID, info.ID)
		if err != nil {
			return err
		}
		var evl []events.Event
		if gone {
			if _, err = s.recompute(ctx, tx, ws, []uuid.UUID{info.ID}); err != nil {
				return err
			}
			d, err := s.store.DemandOf(ctx, tx, ws, info.ID)
			if err != nil {
				return err
			}
			evl = evs(EventRequestUnlinked(r.CustomerID, r.ID, info.ID, d.Requests, write))
		}
		if out, err = s.demandView(ctx, tx, actor, ws, info.ID); err != nil {
			return err
		}
		return emitAll(ctx, tx, evl)
	})
	return out, err
}
