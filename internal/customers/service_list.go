package customers

import (
	"context"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// actorKey is the principal part of a cursor binding: every field that tells principals apart (user, member and actor type, actor id, credential kind and
// id, on-behalf-of, view-as) and the permission class that changes the result (financial read).
func actorKey(a reqctx.Actor, financial bool) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%t", a.UserID, a.MemberType, a.ActorType, a.ActorID, a.Credential.Kind, a.Credential.ID, a.OnBehalfOf, a.ViewAsID, financial)
}

// List is listCustomers: a keyset page over the six sorts, in the order of order_by and order_dir with the id as tie-break. The page is read through
// the visibility composer (customer.read with its scopes); merged-away rows are never listed (RULE-8), archived ones only with include_archived
// (RULE-4). The cursor is sealed and bound to the workspace, the actor, the order and the filters. Ordering by arr_base_cents needs
// customer.financial.read for the whole workspace (RULE-3: 403), else the order would reveal the ARR of rows the actor cannot see.
func (s *Service) List(ctx context.Context, actor reqctx.Actor, q ListQuery) (page Page, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return page, err
	}
	if err = staffOnly(actor); err != nil {
		return page, err
	}
	spec, err := specOf(q)
	if err != nil {
		return page, err
	}
	ctx = reqctx.WithActor(ctx, actor)
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		all, err := s.canFinancialAll(ctx, actor)
		if err != nil {
			return err
		}
		if spec.Order.Financial && !all {
			return FinancialReadRequired("order_by")
		}
		bind := bindOf(actorKey(actor, all), ws, spec.Query)
		if spec.After, err = s.open(q.After, bind); err != nil {
			return err
		}
		page, err = s.read(ctx, tx, actor, spec, all, bind)
		return err
	})
	return page, err
}

func (s *Service) read(ctx context.Context, tx db.Querier, actor reqctx.Actor, spec ListSpec, all bool, bind []byte) (Page, error) {
	rows, curs, err := s.store.List(ctx, tx, s.vis, actor, spec)
	if err != nil {
		return Page{}, err
	}
	hasNext, end, rows, err := s.page(rows, curs, spec.Limit-1, bind)
	if err != nil {
		return Page{}, err
	}
	p := Page{Nodes: make([]View, 0, len(rows)), PageInfo: PageInfo{HasNextPage: hasNext, EndCursor: end}}
	for _, c := range rows {
		v, err := s.view(ctx, tx, actor, c, boolOf(all))
		if err != nil {
			return Page{}, err
		}
		p.Nodes = append(p.Nodes, v)
	}
	if spec.Query.Count {
		n, capped, err := s.store.Count(ctx, tx, s.vis, actor, spec)
		if err != nil {
			return Page{}, err
		}
		p.TotalCount, p.TotalCountCapped = &n, capped
	}
	return p, nil
}

// boolOf makes the per-row decision cheap: a workspace-wide financial read answers for every row; otherwise nil asks per row (customer-scoped grants).
func boolOf(all bool) *bool {
	if all {
		return &all
	}
	return nil
}
