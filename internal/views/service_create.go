package views

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Create(ctx context.Context, a reqctx.Actor, in CreateInput) (View, error) {
	if in.Scope == ScopePersonal {
		if err := s.authz.Require(ctx, a, "view.create", authz.Scope{}, false); err != nil {
			return View{}, err
		}
	} else if err := s.authz.Require(ctx, a, "view.create.shared", authz.Scope{}, false); err != nil {
		return View{}, err
	}
	if err := validateCreate(in); err != nil {
		return View{}, err
	}
	n, probs := filter.Validate(filter.Ctx{MemberType: string(a.MemberType)}, in.Entity, in.Filter)
	if len(probs) != 0 {
		return View{}, filterProblems(probs)
	}
	if err := storedFilterOK(n.AST); err != nil {
		return View{}, err
	}
	v := View{ID: s.newID(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Entity: in.Entity, Scope: in.Scope, TeamID: in.TeamID, Name: strings.TrimSpace(in.Name), SortKey: in.SortKey, Filter: n.AST, Display: in.Display, Version: 1, LastVersionNo: 1}
	var out View
	err := s.tx.InTx(ctx, a, func(ctx context.Context, tx db.Tx, emit events.Emitter) error {
		var err error
		out, err = s.store.Create(ctx, tx, a, v, versioned(v, a), limitFor(v.Scope))
		if err != nil {
			return err
		}
		return emit.Emit(ctx, created(out))
	})
	return out, err
}
