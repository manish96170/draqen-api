package workflowhttp

import (
	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// LifecycleModule (name workflow-lifecycle, the merge module of contract/workflow-lifecycle.yaml) registers the three F06-06 operations that
// have a production happy path today and need no Idempotency-Key: getWorkflow, proposeStatusMapping and listGateTypes. They read and
// write the workflows row, the usage tables, the status table and gate_types, and need nothing that boot does not wire.
//
// The other F06-06 operations stay in the designed fragment contract/workflow.yaml. Their handlers are built and tested (patchWorkflowDraft,
// validateWorkflowDraft, publishWorkflowDraft, discardWorkflowDraft, restoreWorkflowVersion) but cannot succeed in production yet:
//   - no config.Domain "workflow" is passed to boot (bootstrap.Options.Domains is empty), so app.Config cannot open, validate or publish a
//     workflow draft (config.ErrUnknownDomain);
//   - the publish domain reads workflow.transition_mode for every team that uses the workflow, and no settings registry is wired in boot;
//   - archiveWorkflow and restoreWorkflow are POSTs that must replay a stored response for an Idempotency-Key; boot wires no IdemStoreBody route
//     for them (claim-only would not replay), so they mount when that replay is wired (lane A). Handlers and service are built and tested.
//   - a publish that changes an SLA pause fails closed (publish.UnavailableSLA: module 05 has no applier).
//
// createWorkflow has no service (seeds, clone and the workflows.max limit are not built). listWorkflows and listWorkflowVersions need a keyset
// cursor, and main has no stable server cursor key to sign it with.
type LifecycleModule struct{}

// Name is the module name.
func (LifecycleModule) Name() string { return "workflow-lifecycle" }

// Register binds each mounted operation id to its handler.
func (LifecycleModule) Register(app *bootstrap.App) error {
	svc, err := lifecycle.New(lifecycle.Deps{Authz: app.Authz, Store: lifecycle.PgStore{}, Live: publish.PgStore{}, Drafts: publish.PgStore{},
		Registry: lifecycle.GatesRegistry{R: gates.Launch(gates.Deps{})}, Emit: teamtypes.PgEmitter{}, Entitlements: app.Entitlements})
	if err != nil {
		return err
	}
	planner, err := rebind.NewPlanner(app.Authz, rebind.PgStatuses{})
	if err != nil {
		return err
	}
	d := Deps{DB: app.DB, Gate: app.Authz, Lifecycle: svc, Mapper: planner}
	app.Router.Handle("getWorkflow", GetWorkflow(d))
	app.Router.Handle("proposeStatusMapping", ProposeStatusMapping(d))
	app.Router.Handle("listGateTypes", ListGateTypes(d))
	return nil
}
