package workflowhttp

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// stored builds a stored-body route: the router runs Authorize before it serves a stored answer, so a caller whose permission was revoked after the
// first request cannot read the stored response. Each callback asks exactly the atoms the handler and the service ask before the same write, with
// the same hide flag, and derives the op classes from the request body the router hashed.
func stored(app *bootstrap.App, f func(context.Context, authz.Authorizer, *router.Request) error) router.IdemRoute {
	return router.IdemRoute{Mode: router.IdemStoreBody, Authorize: func(ctx context.Context, r *router.Request) error {
		return f(ctx, app.Authz, r)
	}}
}

func workflowEdit(ctx context.Context, g authz.Authorizer, r *router.Request) error {
	return g.Require(ctx, r.Actor, "workflow.edit", authz.Scope{}, false)
}

func workflowPublish(ctx context.Context, g authz.Authorizer, r *router.Request) error {
	return g.Require(ctx, r.Actor, "workflow.publish", authz.Scope{}, false)
}

func versionRestore(ctx context.Context, g authz.Authorizer, r *router.Request) error {
	if err := g.Require(ctx, r.Actor, "config.version.restore", authz.Scope{}, false); err != nil {
		return err
	}
	return g.Require(ctx, r.Actor, "workflow.publish", authz.Scope{}, false)
}

// patchAtoms asks workflow.edit and the atoms of the op classes in the body (draft.Authorize, the check of Patch and PatchDirect).
func patchAtoms(ctx context.Context, g authz.Authorizer, r *router.Request) error {
	var b patchBody
	if err := r.Bind(&b); err != nil {
		return err
	}
	ops, err := decodeOps(b.Ops)
	if err != nil {
		return err
	}
	return draft.Authorize(ctx, g, r.Actor, ops)
}

// IdempotencyRoutes declares the stored-body replay of the idempotent workflow writes. Every body is far below the 64 KB bound.
func (LifecycleModule) IdempotencyRoutes(app *bootstrap.App) map[string]router.IdemRoute {
	return map[string]router.IdemRoute{
		"archiveWorkflow":        stored(app, workflowEdit),
		"restoreWorkflow":        stored(app, workflowEdit),
		"patchWorkflowDraft":     stored(app, patchAtoms),
		"publishWorkflowDraft":   stored(app, workflowPublish),
		"restoreWorkflowVersion": stored(app, versionRestore),
	}
}
