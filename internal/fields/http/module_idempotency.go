package fieldshttp

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// replayAuth builds the Authorize callback of a stored-body route: the router runs it before it serves a stored answer, so a caller whose
// permission was revoked after the first request cannot read the stored response. Each callback asks exactly the atoms the service asks
// before the same write (internal/fields service_*.go, internal/fieldcfg service_matrix_*.go), with the same hide flag.
func replayAuth(app *bootstrap.App, check func(ctx context.Context, g authz.Authorizer, a reqctx.Actor, r *router.Request) error) func(context.Context, *router.Request) error {
	return func(ctx context.Context, r *router.Request) error { return check(ctx, app.Authz, r.Actor, r) }
}

func manage(ctx context.Context, g authz.Authorizer, a reqctx.Actor, _ *router.Request) error {
	return g.Require(ctx, a, "field.definition.manage", authz.Scope{}, true)
}

// create also asks role_field.manage for a role field, as Service.Create does; the body is the one the router hashed, so it is the same request.
func create(ctx context.Context, g authz.Authorizer, a reqctx.Actor, r *router.Request) error {
	var b createBody
	if err := r.Bind(&b); err != nil {
		return err
	}
	if err := g.Require(ctx, a, "field.definition.manage", authz.Scope{}, true); err != nil {
		return err
	}
	if b.IsRoleField {
		return g.Require(ctx, a, "role_field.manage", authz.Scope{}, true)
	}
	return nil
}

func configEdit(ctx context.Context, g authz.Authorizer, a reqctx.Actor, _ *router.Request) error {
	return g.Require(ctx, a, "field.config.edit", authz.Scope{}, false)
}

func versionRestore(ctx context.Context, g authz.Authorizer, a reqctx.Actor, _ *router.Request) error {
	if err := g.Require(ctx, a, "config.version.restore", authz.Scope{}, false); err != nil {
		return err
	}
	return g.Require(ctx, a, "field.config.publish", authz.Scope{}, false)
}

func publish(ctx context.Context, g authz.Authorizer, a reqctx.Actor, _ *router.Request) error {
	return g.Require(ctx, a, "field.config.publish", authz.Scope{}, false)
}

func stored(app *bootstrap.App, f func(context.Context, authz.Authorizer, reqctx.Actor, *router.Request) error) router.IdemRoute {
	return router.IdemRoute{Mode: router.IdemStoreBody, Authorize: replayAuth(app, f)}
}

// IdempotencyRoutes declares the stored-body replay of the field definition writes (the body is a FieldDef, far below the 64 KB bound).
func (DefsModule) IdempotencyRoutes(app *bootstrap.App) map[string]router.IdemRoute {
	return map[string]router.IdemRoute{
		"createField":     stored(app, create),
		"updateField":     stored(app, manage),
		"putFieldOptions": stored(app, manage),
		"archiveField":    stored(app, manage),
		"restoreField":    stored(app, manage),
	}
}

// IdempotencyRoutes declares the stored-body replay of the field config writes.
func (MatrixModule) IdempotencyRoutes(app *bootstrap.App) map[string]router.IdemRoute {
	return map[string]router.IdemRoute{
		"putFieldConfigCells":       stored(app, configEdit),
		"restoreFieldConfigVersion": stored(app, versionRestore),
		"publishFieldConfigDraft":   stored(app, publish),
	}
}
