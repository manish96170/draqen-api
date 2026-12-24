package customers

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// TopRequested is topRequested (RULE-27): ranked behind the central issue visibility, which fails closed without the L1b provider (an empty list).
// Revenue ordering needs customer.financial.read over the workspace (403 otherwise); revenue is absent from the nodes without it. hidden_count is not
// returned at launch (F14 6.4, R2-S11).
func (s *Service) TopRequested(ctx context.Context, actor reqctx.Actor, q TopQuery) (out TopRequested, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if q.By == "" {
		q.By = "customers"
	}
	if q.Limit == 0 {
		q.Limit = TopDefaultLimit
	}
	var f fields
	if q.By != "customers" && q.By != "requests" && q.By != "revenue" {
		f.add("by", "invalid", "customers, requests or revenue.")
	}
	if q.Limit < 1 || q.Limit > TopMaxLimit {
		f.add("limit", "invalid", "Between 1 and 50.")
	}
	if err = f.err(); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		if err := s.canReadAll(ctx, actor); err != nil { // the aggregates cover every customer: a customer-scoped grant is refused
			return err
		}
		fin, err := s.canFinancialAggregate(ctx, actor)
		if err != nil {
			return err
		}
		if q.By == "revenue" && !fin {
			return FinancialReadRequired("by")
		}
		rows, err := s.store.TopRequested(ctx, tx, s.vis, actor, ws, q, q.Limit)
		if err != nil {
			return err
		}
		out.Currency, err = s.baseCurrency(ctx, tx, ws)
		out.Nodes = []TopNode{}
		for _, r := range rows {
			d, derr := s.demandOut(ctx, tx, actor, ws, r.Demand)
			if derr != nil {
				return derr
			}
			out.Nodes = append(out.Nodes, TopNode{IssueID: r.ID, Identifier: r.Team + "-" + itoa64(r.Number), Title: r.Title, StatusCategory: r.StatusCategory, Demand: d})
		}
		return err
	})
	return out, err
}
