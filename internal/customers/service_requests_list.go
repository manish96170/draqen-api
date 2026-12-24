package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const requestsPurpose = "customers.requests"

type requestCursor struct {
	I uuid.UUID `json:"i"`
}

// ListRequests is listCustomerRequests / listCustomerRequestsForCustomer: newest first, keyset-paged, customer_request.read on the workspace or the
// customer. A request list without a workspace grant is limited to the customers the actor holds the atom for (per-row decision on the page).
func (s *Service) ListRequests(ctx context.Context, actor reqctx.Actor, q RequestListQuery) (out RequestPage, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	n := q.First
	var f fields
	switch {
	case n == 0:
		n = DefaultPageSize
	case n < 0 || n > MaxPageSize:
		f.add("first", "invalid", "Between 1 and 250.")
	}
	if err = checkRequestFields(nil, nil, strPtr(q.State), q.Source); err != nil {
		return out, err
	}
	if err = f.err(); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		if err := s.mayAny(ctx, actor, AtomRequestRead); err != nil {
			return err
		}
		flt := RequestFilter{State: q.State, Src: q.Source, Q: q.Q, Unlinked: q.Unlinked}
		if q.IssueID != nil {
			flt.IssueID = *q.IssueID
		}
		if q.CustomerRef != "" {
			c, err := s.store.Get(ctx, tx, s.vis, actor, q.CustomerRef)
			if err != nil {
				return err
			}
			flt.Customer = c.ID
		}
		if flt.AfterAt, err = s.requestAfter(ctx, tx, actor, ws, q.After); err != nil {
			return err
		}
		out, err = s.requestsPage(ctx, tx, actor, ws, flt, n)
		return err
	})
	return out, err
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// requestAfter opens the cursor (principal-bound, id only) and re-reads the position of that request in the transaction; a request that is gone, or is not one the
// actor may read, makes the cursor stale (no position is ever taken from the token).
func (s *Service) requestAfter(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, token string) (*RequestPos, error) {
	if token == "" {
		return nil, nil
	}
	if s.opt.Ring == nil {
		return nil, ErrNoCursorKey
	}
	raw, err := s.opt.Ring.Open(requestsPurpose, notesBind(actor, ws, uuid.Nil), token)
	var c requestCursor
	if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil {
		return nil, BadCursor()
	}
	r, err := s.store.RequestGet(ctx, tx, ws, c.I)
	if err != nil {
		return nil, CursorStale()
	}
	if ok, err := s.canReadRequest(ctx, actor, r.CustomerID); err != nil || !ok {
		if err == nil {
			err = CursorStale()
		}
		return nil, err
	}
	return &RequestPos{ID: r.ID, At: r.CreatedAt}, nil
}

// requestsPage reads raw keyset batches and keeps only the requests the actor may read, until n+1 readable rows (or the end) are found: has_next_page and the
// cursor therefore reflect readable rows only. The cursor holds just the id of the last RETURNED row; its position is re-read server-side.
func (s *Service) requestsPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, n int) (RequestPage, error) {
	p := RequestPage{Nodes: []Request{}}
	var keep []RequestRow
	allow := map[uuid.UUID]bool{}
	for len(keep) <= n {
		rows, err := s.store.RequestsPage(ctx, tx, s.vis, actor, ws, f, n+1)
		if err != nil {
			return p, err
		}
		for _, r := range rows {
			ok, seen := allow[r.CustomerID]
			if !seen {
				if ok, err = s.canReadRequest(ctx, actor, r.CustomerID); err != nil {
					return p, err
				}
				allow[r.CustomerID] = ok
			}
			if ok {
				keep = append(keep, r)
			}
		}
		if len(rows) < n+1 {
			break
		}
		last := rows[len(rows)-1]
		f.AfterAt = &RequestPos{ID: last.ID, At: last.CreatedAt}
	}
	if len(keep) > n {
		keep, p.PageInfo.HasNextPage = keep[:n], true
	}
	var ids []uuid.UUID
	for _, r := range keep {
		ids = append(ids, r.ID)
	}
	li, err := s.store.LinkedIssues(ctx, tx, s.vis, actor, ws, ids)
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

func (s *Service) canReadRequest(ctx context.Context, actor reqctx.Actor, customer uuid.UUID) (bool, error) {
	d, err := s.authz.Can(ctx, actor, AtomRequestRead, rowScope(customer))
	return d.Allow, err
}
