package teams

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Atoms of the team operations (F03 section 6, permission catalogue).
const (
	atomTeamCreate     = "team.create"
	atomTeamEdit       = "team.edit"
	atomTeamKeyChange  = "team.key.change"
	atomPrivateViewAll = "team.private.view_all"
	atomIssueCreate    = "issue.create"
)

// Service is the teams service core. Callers open the tenant transaction (db.WithTx with the actor in ctx) and pass it; the workspace is the actor's.
// Every method authorizes the actor itself and answers a team the actor may not see exactly like an absent one.
type Service struct {
	store  Store
	events Events
	gate   authz.Authorizer
	counts IssueCounts
}

// New builds the service; counts may be nil until F04 supplies the issue counter (the key impact then reports 0 redirected issues).
func New(st Store, ev Events, gate authz.Authorizer, counts IssueCounts) (*Service, error) {
	if st == nil || ev == nil || gate == nil {
		return nil, ErrBadDeps
	}
	return &Service{store: st, events: ev, gate: gate, counts: counts}, nil
}

// tenant returns the actor of ctx after checking that tx is the transaction the DB layer opened for that actor's workspace and that it can write.
func tenant(ctx context.Context, tx db.Querier, write bool) (reqctx.Actor, error) {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok || a.WorkspaceID == uuid.Nil {
		return reqctx.Actor{}, ErrNoActor
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Workspace != a.WorkspaceID || !db.SameTx(ti.Q, tx) || (write && !ti.Writes) {
		return reqctx.Actor{}, ErrTenantMismatch
	}
	return a, nil
}

// visible tells whether the actor may see the team: a public team, a member of it, or team.private.view_all. A system actor (no user) sees every team.
func (s *Service) visible(ctx context.Context, q db.Querier, a reqctx.Actor, t Team) (bool, error) {
	if !t.IsPrivate || a.UserID == uuid.Nil {
		return true, nil
	}
	m, err := s.store.IsMember(ctx, q, a.WorkspaceID, a.UserID, t.ID)
	if err != nil || m {
		return m, err
	}
	d, err := s.gate.Can(ctx, a, atomPrivateViewAll, authz.Scope{})
	return d.Allow, err
}
