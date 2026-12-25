package workflowhttp

import (
	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// LifecycleModule (name workflow-lifecycle, the merge module of contract/workflow-lifecycle.yaml) registers the F06-06 operations whose
// dependencies all exist at boot: the reads getWorkflow, proposeStatusMapping and listGateTypes, and the writes archiveWorkflow, restoreWorkflow,
// patchWorkflowDraft, validateWorkflowDraft, publishWorkflowDraft, discardWorkflowDraft and restoreWorkflowVersion. The idempotent writes replay a
// stored body (IdempotencyRoutes); the draft writes use the config domain "workflow" that the module declares (ConfigDomains).
//
// Fail-closed paths of the publish (the transaction rolls back whole, nothing is written, and the answer is 503 service_unavailable):
//   - a publish that changes an SLA pause flag: publish.UnavailableSLA (module 05 port of lane E does not exist; the F06-16 adapter is not wired);
//   - a publish that changes a status category: publish.UnavailableRecompute (issues.recompute_status_category has no worker handler).
//
// Still designed in contract/workflow.yaml: createWorkflow has no service (seeds, clone and the workflows.max limit are not built); listWorkflows
// and listWorkflowVersions page with a keyset cursor, and boot has no cursor ring until CURSOR_KEY_REF is set; their handlers are not built.
type LifecycleModule struct{}

// Name is the module name.
func (LifecycleModule) Name() string { return "workflow-lifecycle" }

// Register binds each mounted operation id to its handler.
func (LifecycleModule) Register(app *bootstrap.App) error {
	svc, err := lifecycle.New(lifecycle.Deps{Authz: app.Authz, Store: lifecycle.PgStore{}, Live: publish.PgStore{}, Drafts: publish.PgStore{}, Config: app.Config,
		Registry: lifecycle.GatesRegistry{R: gates.Launch(gates.Deps{})}, Emit: teamtypes.PgEmitter{}, Entitlements: app.Entitlements})
	if err != nil {
		return err
	}
	planner, err := rebind.NewPlanner(app.Authz, rebind.PgStatuses{})
	if err != nil {
		return err
	}
	dom, err := domain(app)
	if err != nil {
		return err
	}
	pub, err := publish.New(app.Authz, app.Config, publish.PgStore{}, dom, draft.PgLive{}, nil)
	if err != nil {
		return err
	}
	drafts, err := draft.New(app.Authz, app.Config, draft.PgLive{}, nil)
	if err != nil {
		return err
	}
	d := Deps{DB: app.DB, Gate: app.Authz, Lifecycle: svc, Mapper: planner, Drafts: drafts, Publisher: pub, Ent: app.Entitlements}
	for id, h := range map[string]router.Handler{
		"getWorkflow": GetWorkflow(d), "proposeStatusMapping": ProposeStatusMapping(d), "listGateTypes": ListGateTypes(d),
		"archiveWorkflow": ArchiveWorkflow(d), "restoreWorkflow": RestoreWorkflow(d), "patchWorkflowDraft": PatchWorkflowDraft(d),
		"validateWorkflowDraft": ValidateWorkflowDraft(d), "publishWorkflowDraft": PublishWorkflowDraft(d),
		"discardWorkflowDraft": DiscardWorkflowDraft(d), "restoreWorkflowVersion": RestoreWorkflowVersion(d)} {
		app.Router.Handle(id, h)
	}
	return nil
}
