package workflowhttp_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// life is every F06-06 port in memory.
type life struct {
	view      lifecycle.View
	bound     bool
	validOK   bool
	plus      bool
	calls     []string
	patchIn   draft.PatchInput
	directIn  publish.DirectInput
	pubIn     publish.PublishInput
	pubOut    publish.PublishResult
	restoreIn publish.RestoreInput
	nodraft   bool
	anyID     bool
}

func (l *life) Get(_ context.Context, _ db.Querier, _ reqctx.Actor, wf uuid.UUID, withDraft bool) (lifecycle.View, error) {
	l.calls = append(l.calls, "get")
	if wf != wf1 && !l.anyID {
		return lifecycle.View{}, apperr.NotFound("workflow")
	}
	v := l.view
	if !withDraft {
		v.Draft = nil
	}
	return v, nil
}

func (l *life) Archive(_ context.Context, _ db.Tx, _ reqctx.Actor, _ uuid.UUID) (lifecycle.View, error) {
	l.calls = append(l.calls, "archive")
	if l.bound {
		return lifecycle.View{}, apperr.Conflict(nil)
	}
	return l.view, nil
}

func (l *life) Restore(_ context.Context, _ db.Tx, _ reqctx.Actor, _ uuid.UUID) (lifecycle.View, error) {
	l.calls = append(l.calls, "restore")
	return l.view, nil
}

func (l *life) Discard(context.Context, db.Tx, reqctx.Actor, uuid.UUID) error {
	l.calls = append(l.calls, "discard")
	if l.nodraft {
		return apperr.NotFound("draft")
	}
	return nil
}

func (l *life) Validate(context.Context, db.Tx, reqctx.Actor, uuid.UUID) (config.Validation, error) {
	l.calls = append(l.calls, "validate")
	return config.Validation{OK: l.validOK, Errors: []config.Issue{{Path: "/statuses", Code: "workflow.no_default_status", Message: "x"}}}, nil
}

func (l *life) ValidateDraft(context.Context, db.Tx, uuid.UUID) (config.Validation, error) {
	l.calls = append(l.calls, "validate-draft")
	return config.Validation{OK: true}, nil
}

func (l *life) GateTypes(context.Context, db.Querier, reqctx.Actor) ([]lifecycle.GateType, error) {
	return []lifecycle.GateType{{Key: "comment_required", SchemaVersion: 1, ParamsSchema: []byte(`{"type":"object"}`), ApplicableOn: []string{"transition"}, Available: true}}, nil
}

func (l *life) Propose(_ context.Context, _ db.Querier, _ reqctx.Actor, _, to uuid.UUID) ([]rebind.Pair, error) {
	if to != wf2 && !l.anyID {
		return nil, rebind.ErrWorkflowNotFound
	}
	return []rebind.Pair{{From: s1, To: s2, Basis: rebind.BasisSameName}}, nil
}

func (l *life) Patch(_ context.Context, _ db.Tx, in draft.PatchInput) (draft.Result, error) {
	l.calls = append(l.calls, "patch")
	l.patchIn = in
	return draft.Result{Draft: config.Draft{ID: id("draft"), Version: 4, BaseVersion: 2, Status: "open", Document: []byte(`{"v":1,"workflow":{"name_i18n":{"en":"One"}},"statuses":[],"transitions":[],"sla_pause_status_ids":[],"deletions":[]}`)}}, nil
}

func (l *life) Publish(_ context.Context, _ db.Tx, in publish.PublishInput) (publish.PublishResult, error) {
	l.calls = append(l.calls, "publish")
	l.pubIn = in
	return l.pubOut, nil
}

func (l *life) PatchDirect(_ context.Context, _ db.Tx, in publish.DirectInput) (publish.PublishResult, error) {
	l.calls = append(l.calls, "direct")
	l.directIn = in
	return publish.PublishResult{Number: 7, VersionID: id("v7")}, nil
}

func (l *life) RestoreVersion(_ context.Context, _ db.Tx, in publish.RestoreInput) (config.Draft, error) {
	l.calls = append(l.calls, "restore-version")
	l.restoreIn = in
	return config.Draft{ID: id("draft"), Version: 1, Status: "open", Document: []byte(`{"v":1,"workflow":{"name_i18n":{"en":"One"}},"statuses":[],"transitions":[],"sla_pause_status_ids":[],"deletions":[]}`)}, nil
}

func (l *life) Has(context.Context, uuid.UUID, string) bool { return l.plus }

// publisher adapts life to workflowhttp.Publisher: Restore of the interface is the version restore, not the workflow restore.
type publisher struct{ *life }

func (p publisher) Restore(ctx context.Context, tx db.Tx, in publish.RestoreInput) (config.Draft, error) {
	return p.RestoreVersion(ctx, tx, in)
}

func (publisher) ListVersions(context.Context, db.Querier, reqctx.Actor, uuid.UUID, int, int) (publish.VersionPage, error) {
	return publish.VersionPage{}, nil
}

func lifeDeps(l *life, g authz.Authorizer) workflowhttp.Deps {
	return workflowhttp.Deps{DB: &testkit.DB{}, Gate: g, Lifecycle: l, Mapper: l, Drafts: l, Publisher: publisher{l}, Ent: l}
}

func lifeServer(t *testing.T, l *life, g authz.Authorizer) *testkit.Server {
	t.Helper()
	d := lifeDeps(l, g)
	routes := lifeRoutes()
	h := map[string]router.Handler{
		"getWorkflow": workflowhttp.GetWorkflow(d), "archiveWorkflow": workflowhttp.ArchiveWorkflow(d), "restoreWorkflow": workflowhttp.RestoreWorkflow(d),
		"proposeStatusMapping": workflowhttp.ProposeStatusMapping(d), "listGateTypes": workflowhttp.ListGateTypes(d),
		"patchWorkflowDraft": workflowhttp.PatchWorkflowDraft(d), "validateWorkflowDraft": workflowhttp.ValidateWorkflowDraft(d),
		"publishWorkflowDraft": workflowhttp.PublishWorkflowDraft(d), "discardWorkflowDraft": workflowhttp.DiscardWorkflowDraft(d),
		"restoreWorkflowVersion": workflowhttp.RestoreWorkflowVersion(d)}
	return testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: h})
}

// lifeRoutes is the generated table for the three mounted operations and the hand-built ones for the designed ones (their fragment is
// designed, so the generator emits no route for them), with the atoms of contract/workflow.yaml.
func lifeRoutes() []router.Route {
	var out []router.Route
	for _, r := range gen.Routes {
		switch r.OperationID {
		case "getWorkflow", "proposeStatusMapping", "listGateTypes":
			r.Idempotent, r.Entitlement = false, ""
			out = append(out, r)
		}
	}
	rt := func(m, p, op string, atoms ...string) router.Route {
		return router.Route{Method: m, Pattern: p, OperationID: op, Auth: "bearer", Module: "workflow", Permissions: atoms}
	}
	return append(out,
		rt("POST", "/v1/workflows/{id}/archive", "archiveWorkflow", "workflow.edit"),
		rt("POST", "/v1/workflows/{id}/restore", "restoreWorkflow", "workflow.edit"),
		rt("PATCH", "/v1/workflows/{id}", "patchWorkflowDraft", "workflow.edit"),
		rt("POST", "/v1/workflows/{id}/validate", "validateWorkflowDraft", "workflow.edit"),
		rt("POST", "/v1/workflows/{id}/publish", "publishWorkflowDraft", "workflow.publish"),
		rt("DELETE", "/v1/workflows/{id}/draft", "discardWorkflowDraft", "workflow.edit"),
		rt("POST", "/v1/workflows/{id}/versions/{number}/restore", "restoreWorkflowVersion", "config.version.restore", "workflow.publish"))
}

func newLife() *life {
	return &life{view: lifecycle.View{Row: lifecycle.Row{ID: wf1, NameI18n: map[string]string{"en": "One"}, NameDefault: "One", Version: 2, PublishedVersion: 1}}, validOK: true}
}
