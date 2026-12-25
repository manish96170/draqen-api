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
// it asks what the service asks before the same write, in the service order: the team of the cycle is visible (404), cycle.capacity.edit with the own_only
// attributes of the rows of the body the router hashed (403), then cycles.capacity_enabled (a read error or false refuses: 503 or 409 capacity_disabled).
// Row eligibility and the row count are state of the write, not permissions: a stored success is replayed even if a member left the team since.
func (Module) IdempotencyRoutes(app *bootstrap.App) map[string]router.IdemRoute {
	return replayRoutes(app, PgStore{}, SettingsCapacity{Settings: app.Settings})
}

func replayRoutes(app *bootstrap.App, st Store, set CapacitySetting) map[string]router.IdemRoute {
	return map[string]router.IdemRoute{
		"putCycleCapacity": {Mode: router.IdemStoreBody, Authorize: func(ctx context.Context, r *router.Request) error {
			return replayCapacity(ctx, app, st, set, r)
		}},
	}
}

func replayCapacity(ctx context.Context, app *bootstrap.App, st Store, set CapacitySetting, r *router.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	rows, err := readCapacity(r)
	if err != nil {
		return err
	}
	return app.DB.Read(ctx, func(ctx context.Context, q db.Querier) error {
		return mapErr(replayChecks(ctx, app.Authz, st, set, q, r, id, rows))
	})
}

func replayChecks(ctx context.Context, g authz.Authorizer, st Store, set CapacitySetting, q db.Querier, r *router.Request, id uuid.UUID, rows []CapacityInput) error {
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
	if err := g.Require(ctx, a, atomCapacityEdit, authz.Scope{TeamID: c.TeamID, Attrs: capacityAttrs(a.UserID, rows)}, false); err != nil {
		return err
	}
	if isNil(set) {
		return ErrNoCapacity
	}
	on, err := set.Enabled(ctx, q, a.WorkspaceID, c.TeamID)
	if err != nil {
		return err
	}
	if !on {
		return ErrCapacityDisabled
	}
	return nil
}
