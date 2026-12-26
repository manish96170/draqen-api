package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// requestsPage serves a page of the requests the actor may read. The per-row authorizer decides every row (see pageShape); an unconditional workspace allow skips the
// per-row call. The call reads at most MaxListScan raw rows; when that bound is reached before n+1 readable rows were found AND more rows exist, the plan cannot
// be paged safely and the call is refused with 422 scope_too_complex (never a cursor that names a row the actor cannot read).
// OWNER-VISIBLE LIMIT (accepted, B93 default): that 422 tells the caller that at least MaxListScan raw rows match its filters beyond the readable ones, a COUNT
// THRESHOLD about rows it may not read; it names no row, customer or value. A filter can probe that threshold only; no other pagination is invented.
func (s *Service) requestsPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, n int) (RequestPage, error) {
	p := RequestPage{Nodes: []Request{}}
	trivial, err := s.pageShape(ctx, actor)
	if err != nil {
		return p, err
	}
	keep, err := s.scanReadable(ctx, tx, actor, ws, f, n, trivial)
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

// scanReadable reads raw keyset batches and keeps the rows the authorizer allows until n+1 are found or the rows end; reaching MaxListScan raw rows first is
// scope_too_complex.
func (s *Service) scanReadable(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, n int, trivial bool) ([]RequestRow, error) {
	var keep []RequestRow
	allow := map[uuid.UUID]bool{}
	scanned := 0
	for len(keep) <= n {
		if scanned >= MaxListScan {
			// the budget is spent: is there ANOTHER raw row? Exactly MaxListScan rows that end the list are a complete (short) page, not scope_too_complex.
			more, err := s.store.RequestsPage(ctx, tx, s.vis, actor, ws, f, 1)
			if err != nil {
				return nil, err
			}
			if len(more) == 0 {
				break
			}
			return nil, ScopeTooComplex()
		}
		want := min(n+1, MaxListScan-scanned)
		rows, err := s.store.RequestsPage(ctx, tx, s.vis, actor, ws, f, want)
		if err != nil {
			return nil, err
		}
		scanned += len(rows)
		if s.scanned != nil {
			s.scanned(len(rows))
		}
		for _, r := range rows {
			ok := trivial
			if !trivial {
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
		if len(rows) < want { // fewer rows than asked for: the rows really ended (a batch clamped by the scan budget is full)
			break
		}
		last := rows[len(rows)-1]
		f.AfterAt = &RequestPos{ID: last.ID, At: last.CreatedAt}
	}
	return keep, nil
}
