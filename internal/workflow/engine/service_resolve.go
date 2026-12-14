package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// wsOf is the workspace of the transaction (TxInfo), else of the actor.
func wsOf(ctx context.Context, actor reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if actor.WorkspaceID != uuid.Nil {
		return actor.WorkspaceID, nil
	}
	if a, ok := reqctx.ActorFrom(ctx); ok && a.WorkspaceID != uuid.Nil {
		return a.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}

// view is what one call reads: the epoch it validates against and the generation it may publish under.
type view struct {
	ws    uuid.UUID
	epoch int64
	gen   uint64
}

func (s *Service) view(ctx context.Context, q db.Querier, ws uuid.UUID) (view, error) {
	gen := s.cache.generation(ws)
	ep, err := s.d.Epochs.Workflow(ctx, q, ws)
	return view{ws: ws, epoch: ep, gen: gen}, err
}

func (s *Service) binding(ctx context.Context, q db.Querier, v view, team, typ uuid.UUID) (Binding, error) {
	if b, ok := s.cache.get(v.ws, v.epoch, "bind", team.String(), typ.String()); ok {
		return b.(Binding), nil
	}
	b, err := s.d.Repo.Binding(ctx, q, v.ws, team, typ)
	if err != nil {
		return Binding{}, err
	}
	s.cache.put(v.ws, v.epoch, v.gen, b, "bind", team.String(), typ.String())
	return b, nil
}

func (s *Service) snapshot(ctx context.Context, q db.Querier, v view, wf uuid.UUID) (*Snapshot, error) {
	if x, ok := s.cache.get(v.ws, v.epoch, "wf", wf.String()); ok {
		return x.(*Snapshot), nil
	}
	snap, err := s.d.Repo.Load(ctx, q, v.ws, wf)
	if err != nil {
		return nil, err
	}
	snap.Epoch = v.epoch
	s.cache.put(v.ws, v.epoch, v.gen, snap, "wf", wf.String())
	return snap, nil
}

// bound resolves the enabled binding of (team, type) and the snapshot of its workflow (RULE-28: a missing or disabled binding is ErrTypeNotEnabled).
func (s *Service) bound(ctx context.Context, q db.Querier, v view, team, typ uuid.UUID) (*Snapshot, error) {
	b, err := s.binding(ctx, q, v, team, typ)
	if err != nil {
		return nil, err
	}
	if !b.Enabled {
		return nil, ErrTypeNotEnabled
	}
	return s.snapshot(ctx, q, v, b.WorkflowID)
}

// ResolveWorkflow is the team_issue_types lookup; ErrTypeNotEnabled when the type is missing or disabled in the team (RULE-28).
func (s *Service) ResolveWorkflow(ctx context.Context, q db.Querier, team, typ uuid.UUID) (WorkflowRef, error) {
	ws, err := wsOf(ctx, reqctx.Actor{})
	if err != nil {
		return WorkflowRef{}, err
	}
	v, err := s.view(ctx, q, ws)
	if err != nil {
		return WorkflowRef{}, err
	}
	b, err := s.binding(ctx, q, v, team, typ)
	if err != nil {
		return WorkflowRef{}, err
	}
	if !b.Enabled {
		return WorkflowRef{}, ErrTypeNotEnabled
	}
	return WorkflowRef{WorkflowID: b.WorkflowID, Epoch: v.epoch}, nil
}

// InitialStatus is the live default status of the workflow (the status of a create).
func (s *Service) InitialStatus(ctx context.Context, q db.Querier, wf WorkflowRef) (Status, error) {
	ws, err := wsOf(ctx, reqctx.Actor{})
	if err != nil {
		return Status{}, err
	}
	v, err := s.view(ctx, q, ws)
	if err != nil {
		return Status{}, err
	}
	snap, err := s.snapshot(ctx, q, v, wf.WorkflowID)
	if err != nil {
		return Status{}, err
	}
	if d := snap.Default(); d != nil {
		return *d, nil
	}
	return Status{}, ErrNoDefaultStatus
}

// Invalidate drops the cached state of a workspace (the workspace.config_changed consumer calls it).
func (s *Service) Invalidate(ws uuid.UUID) { s.cache.invalidate(ws) }
