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
	if out.Customers, err = s.demandCustomers(ctx, q, actor, ws, id); err != nil {
		return out, err
	}
	// every accessible request of the issue up to the cap (an issue holds at most MaxIssueRequests live links): pages of MaxPageSize with an id-only keyset
	flt := RequestFilter{IssueID: id}
	var got []RequestRow
	for len(got) < MaxIssueRequests {
		page, err := s.store.RequestsPage(ctx, q, s.vis, actor, ws, flt, MaxPageSize)
		if err != nil {
			return out, err
		}
		for _, r := range page {
			if ok, err := s.canReadRequest(ctx, actor, r.CustomerID); err != nil {
				return out, err
			} else if ok {
				got = append(got, r)
			}
		}
		if len(page) < MaxPageSize {
			break
		}
		last := page[len(page)-1]
		flt.AfterAt = &RequestPos{ID: last.ID, At: last.CreatedAt}
	}
	var rids []uuid.UUID
	for _, r := range got {
		rids = append(rids, r.ID)
	}
	li, err := s.store.LinkedIssues(ctx, q, s.vis, actor, ws, rids)
	if err != nil {
		return out, err
	}
	for _, r := range got {
		out.Requests = append(out.Requests, requestView(r, li[r.ID]))
	}
	return out, nil
}

func (s *Service) demandCustomers(ctx context.Context, q db.Querier, actor reqctx.Actor, ws, issue uuid.UUID) ([]any, error) {
	rows, err := s.store.DemandCustomers(ctx, q, ws, issue)
	if err != nil {
		return nil, err
	}
	cur, err := s.baseCurrency(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, c := range rows {
		b := DemandCustomerBase{CustomerID: c.ID, Name: c.Name, TierKey: c.TierKey, RequestCount: c.Requests}
		fin, err := s.canFinancialRead(ctx, actor, c.ID)
		if err != nil {
			return nil, err
		}
		if !fin {
			out = append(out, b)
			continue
		}
		f := DemandCustomerFin{DemandCustomerBase: b}
		if c.ARRBase != nil {
			f.ARRBase = &Money{Cents: *c.ARRBase, Currency: cur}
		}
		out = append(out, f)
	}
	return out, nil
}
