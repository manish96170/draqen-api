package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var _ bootstrap.IdempotencyModule = Module{}

// IdempotencyRoutes declares the stored-body replay of putCycleCapacity (the body is a list of at most 200 rows, far below the 64 KB bound). The router runs
// Authorize before it serves a stored answer, so a caller whose permission was revoked, or who lost sight of a private team, cannot read the stored response:
// it asks what the service asks before the same write, in this order: the team of the cycle is visible, then cycle.capacity.edit with the own_only attributes of
// the rows of the body the router hashed, with the same hide flag (false: 403).
func (Module) IdempotencyRoutes(app *bootstrap.App) map[string]router.IdemRoute {
	return replayRoutes(app, PgStore{})
}

func replayRoutes(app *bootstrap.App, st Store) map[string]router.IdemRoute {
	return map[string]router.IdemRoute{
		"putCycleCapacity": {Mode: router.IdemStoreBody, Authorize: func(ctx context.Context, r *router.Request) error {
			return replayCapacity(ctx, app, st, r)
		}},
	}
}

func replayCapacity(ctx context.Context, app *bootstrap.App, st Store, r *router.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	rows, err := readCapacity(r)
	if err != nil {
		return err
	}
	return app.DB.Read(ctx, func(ctx context.Context, q db.Querier) error {
		return mapErr(replayChecks(ctx, app.Authz, st, q, r, id, rows))
	})
}

func replayChecks(ctx context.Context, g authz.Authorizer, st Store, q db.Querier, r *router.Request, id uuid.UUID, rows []CapacityInput) error {
	a := r.Actor
	c, err := st.Get(ctx, q, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	if a.UserID != uuid.Nil {
		ok, err := st.TeamVisible(ctx, q, a.WorkspaceID, a.UserID, c.TeamID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
	}
	return g.Require(ctx, a, atomCapacityEdit, authz.Scope{TeamID: c.TeamID, Attrs: capacityAttrs(a.UserID, rows)}, false)
}
