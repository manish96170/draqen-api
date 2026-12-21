package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// Atoms of the team issue types operations (contract/workflow.yaml: putTeamIssueTypes needs both, mode all).
const (
	AtomRead       = "workflow.read"
	AtomEnable     = "issue_type.enable"
	AtomWorkflow   = "team.settings.workflow.edit"
	AtomVisibility = "workflow.status.visibility.manage"
)

// Deps are the collaborators of Service. Every port is mandatory; New rejects a nil one (fail closed, no optional resolver).
type Deps struct {
	Authz   authz.Authorizer
	Store   Store
	Rebinds Rebinds
	Targets rebind.StatusReader
	Mode    engine.ModeSource
	Emit    Emitter
	Bump    Bumper
}

// Service is the team issue types service. Its exported paths authorize themselves; the handlers also check the atoms.
type Service struct{ d Deps }

func New(d Deps) (*Service, error) {
	if d.Authz == nil || d.Store == nil || d.Rebinds == nil || d.Targets == nil || d.Mode == nil || d.Emit == nil || d.Bump == nil {
		return nil, ErrBadDeps
	}
	return &Service{d: d}, nil
}

func wsOf(ctx context.Context, actor reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if actor.WorkspaceID != uuid.Nil {
		return actor.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}
