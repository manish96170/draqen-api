package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) issueDemand(ctx context.Context, q db.Querier, actor reqctx.Actor, ws uuid.UUID, ref string) (IssueDemand, error) {
	id, ok, err := s.store.IssueVisibleRead(ctx, q, s.vis, actor, ws, ref)
	if err != nil {
		return IssueDemand{}, err
	}
	if !ok {
		return IssueDemand{}, IssueNotFound()
	}
	d, err := s.store.DemandOf(ctx, q, ws, id)
	if err != nil {
		return IssueDemand{}, err
	}
	out := IssueDemand{IssueID: id, Customers: []any{}, Requests: []Request{}}
	if out.Demand, err = s.demandOut(ctx, q, actor, ws, d); err != nil {
		return out, err
	}
	rows, err := s.store.DemandCustomers(ctx, q, ws, id)
	if err != nil {
		return out, err
	}
	cur, err := s.baseCurrency(ctx, q, ws)
	if err != nil {
		return out, err
	}
	for _, c := range rows {
		b := DemandCustomerBase{CustomerID: c.ID, Name: c.Name, TierKey: c.TierKey, RequestCount: c.Requests}
		fin, err := s.canFinancialRead(ctx, actor, c.ID)
		if err != nil {
			return out, err
		}
		if !fin {
			out.Customers = append(out.Customers, b)
			continue
		}
		f := DemandCustomerFin{DemandCustomerBase: b}
		if c.ARRBase != nil {
			f.ARRBase = &Money{Cents: *c.ARRBase, Currency: cur}
		}
		out.Customers = append(out.Customers, f)
	}
	reqs, err := s.store.RequestsPage(ctx, q, s.vis, actor, ws, RequestFilter{IssueID: id}, MaxPageSize)
	if err != nil {
		return out, err
	}
	for _, r := range reqs {
		if ok, err := s.canReadRequest(ctx, actor, r.CustomerID); err != nil {
			return out, err
		} else if ok {
			out.Requests = append(out.Requests, requestView(r, nil))
		}
	}
	return out, nil
}
