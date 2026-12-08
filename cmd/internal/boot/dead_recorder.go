package boot

import (
	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// DeadRecorderFor is the OnDead of an SQS worker. An injected Inputs.OnDead wins (a test). Otherwise the recorder is adapters.DeadRecorder over
// the App's database handle and the injected tenancy.WorkspaceResolver: with no resolver there is no recorder and the worker does not start
// (fail closed). The resolver is the extension point of the trust boundary of B52-4: a later per-workspace setting plugs in there. The
// recorder runs without a placement (single database); events.Configure supplies the catalogue.
func (p *Plan) DeadRecorderFor(app *bootstrap.App) (DeadRecorder, error) {
	if p.OnDead != nil {
		return p.OnDead, nil
	}
	if p.Workspaces == nil {
		return nil, &SafeError{Class: "config", Msg: "boot: no DLQ recorder: inject Inputs.Workspaces (a tenancy.WorkspaceResolver) or Inputs.OnDead"}
	}
	rec, err := adapters.DeadRecorder(app.DB, nil, p.Workspaces)
	if err != nil {
		return nil, &SafeError{Class: "config", Msg: "boot: the DLQ recorder could not be built", Cause: err}
	}
	return DeadRecorder(rec), nil
}

// HasDeadRecorder reports whether a recorder can be built, so a worker can refuse before it opens a pool.
func (p *Plan) HasDeadRecorder() bool { return p.OnDead != nil || p.Workspaces != nil }
