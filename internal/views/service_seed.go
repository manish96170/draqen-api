package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) SeedSystem(ctx context.Context, a reqctx.Actor, team uuid.UUID, keys []string) error {
	trusted, ok := reqctx.ActorFrom(ctx)
	if !ok || !trusted.IsSystem() || !sameActor(a, trusted) {
		return apperr.New(apperr.CodeForbidden, "")
	}
	vs := make([]View, 0, len(keys))
	for _, key := range keys {
		vs = append(vs, View{ID: s.newID(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, TeamID: team, Entity: filter.EntityIssue, Scope: ScopeTeam, Name: key, SortKey: key, Filter: seedFilter(team, key), Display: map[string]any{}, Version: 1, LastVersionNo: 1, IsSystem: true, SystemKey: key})
	}
	return s.tx.InTx(ctx, trusted, func(ctx context.Context, tx db.Tx, emit events.Emitter) error {
		if err := s.store.Seed(ctx, tx, trusted, vs); err != nil {
			return err
		}
		for _, v := range vs {
			if err := emit.Emit(ctx, created(v)); err != nil {
				return err
			}
		}
		return nil
	})
}

func seedFilter(team uuid.UUID, key string) filter.AST {
	f := filter.AST{"team": map[string]any{"eq": team.String()}}
	if key == "team.active" {
		f["state"] = map[string]any{"type": map[string]any{"in": []any{"unstarted", "started"}}}
	}
	return f
}
