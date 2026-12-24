package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// requestsPage serves a page of the requests the actor may read. The read scope is IN THE QUERY when the plan is unrestricted or a customer id list (the common
// cases: no inaccessible row is ever read); otherwise rows are filtered one by one and the call reads at most MaxListScan raw rows (the SCAN LIMIT): a page cut
// short by the bound is returned as it is, has_next_page reflects readable rows only and the cursor names only the last RETURNED row, so a repeated call cannot
// amplify the work beyond the bound. A page with no readable row within the bound has no cursor (a documented limit of an inexpressible scope).
func (s *Service) requestsPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, n int) (RequestPage, error) {
	p := RequestPage{Nodes: []Request{}}
	ids, all, sql, err := s.readScope(ctx, actor)
	if err != nil {
		return p, err
	}
	if sql && !all {
		f.Allowed = ids
	}
	keep, err := s.scanReadable(ctx, tx, actor, ws, f, n, sql)
	if err != nil {
		return p, err
	}
	if len(keep) > n {
		keep, p.PageInfo.HasNextPage = keep[:n], true
	}
	return s.renderPage(ctx, tx, actor, ws, p, keep)
}

// renderPage turns the kept rows into nodes with their visible links; the cursor names only the last returned row.
func (s *Service) renderPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, p RequestPage, keep []RequestRow) (RequestPage, error) {
	var rids []uuid.UUID
	for _, r := range keep {
		rids = append(rids, r.ID)
	}
	li, err := s.store.LinkedIssues(ctx, tx, s.vis, actor, ws, rids)
	if err != nil {
		return p, err
	}
	for _, r := range keep {
		p.Nodes = append(p.Nodes, requestView(r, li[r.ID]))
	}
	if len(keep) > 0 {
		if s.opt.Ring == nil {
			return RequestPage{}, ErrNoCursorKey
		}
		raw, _ := json.Marshal(requestCursor{I: keep[len(keep)-1].ID})
		tok, err := s.opt.Ring.Seal(requestsPurpose, notesBind(actor, ws, uuid.Nil), raw)
		if err != nil {
			return RequestPage{}, err
		}
		p.PageInfo.EndCursor = &tok
	}
	return p, nil
}

// scanReadable reads raw keyset batches and keeps the readable rows until n+1 are found, the end is reached or MaxListScan raw rows were read.
func (s *Service) scanReadable(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, n int, sql bool) ([]RequestRow, error) {
	var keep []RequestRow
	allow := map[uuid.UUID]bool{}
	scanned := 0
	for len(keep) <= n && scanned < MaxListScan {
		rows, err := s.store.RequestsPage(ctx, tx, s.vis, actor, ws, f, min(n+1, MaxListScan-scanned))
		if err != nil {
			return nil, err
		}
		scanned += len(rows)
		if s.scanned != nil {
			s.scanned(len(rows))
		}
		for _, r := range rows {
			ok := sql
			if !sql {
				var seen bool
				if ok, seen = allow[r.CustomerID]; !seen {
					if ok, err = s.canReadRequest(ctx, actor, r.CustomerID); err != nil {
						return nil, err
					}
					allow[r.CustomerID] = ok
				}
			}
			if ok {
				keep = append(keep, r)
			}
		}
		if len(rows) < n+1 && scanned < MaxListScan {
			break
		}
		last := rows[len(rows)-1]
		f.AfterAt = &RequestPos{ID: last.ID, At: last.CreatedAt}
	}
	return keep, nil
}
