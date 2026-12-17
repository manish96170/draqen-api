package workflowhttp

import (
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// Module (name workflow-visibility, the merge module of contract/workflow-visibility.yaml) registers the handlers of the status visibility
// operations. The team issue types handlers (GetTeamIssueTypes, PutTeamIssueTypes) are built and tested but not mounted: their operations
// stay in the designed fragment contract/workflow.yaml because they cannot succeed in production yet:
//   - the answer carries transition_mode, read from the setting workflow.transition_mode, and no settings registry is wired in boot, so
//     the key is unknown and the read fails;
//   - a workflow change queues workflow.rebind_run, which needs issues.port.SystemMoveStatus (F04, not merged) and the dual-validity
//     window of the status guard (F06-41); without them the job could not finish and the (team, type) would stay locked.
//
// getAllowedTransitions needs the engine, which has no production gate evaluator (no gates.Matcher implementation) and the same setting.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "workflow-visibility" }

// Register binds each operation id to its handler.
func (Module) Register(app *bootstrap.App) error {
	vis, err := teamtypes.NewVisibility(app.Authz, teamtypes.PgVisStore{}, teamtypes.PgEmitter{}, teamtypes.PgBumper{})
	if err != nil {
		return err
	}
	d := Deps{DB: app.DB, Gate: app.Authz, Visibility: vis}
	app.Router.Handle("getStatusVisibility", GetStatusVisibility(d))
	app.Router.Handle("putStatusVisibility", PutStatusVisibility(d))
	return nil
}
