package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// maxActivityBatches bounds the refill: a feed whose raw rows are hidden in runs longer than this many batches returns a short page.
const maxActivityBatches = 5

// activityFill collects n visible nodes. Rows the actor may not see (request events, links to unreadable projects or issues) are skipped and the next raw
// batch is fetched, so a hidden row never shows as a short page or as has_next_page. has_next_page is true only when a further VISIBLE row was seen, and the
// cursor is sealed at the last row consumed into the page. If maxActivityBatches batches pass without n+1 visible rows and the raw rows are not
// exhausted, the page ends early: it holds what it has, and has_next_page is true from the raw tail (the one case where hidden rows can be inferred).
func (s *Service) activityFill(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws, customer uuid.UUID, after *ActivityPos, n int, bind []byte) (ActivityPage, error) {
	may, err := s.mayReadRequests(ctx, actor, customer)
	if err != nil {
		return ActivityPage{}, err
	}
	counts, err := s.unrestricted(ctx, actor, AtomRequestRead)
	if err != nil {
		return ActivityPage{}, err
	}
	seen, seenIssue := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	p := ActivityPage{Nodes: []ActivityNode{}}
	var last *uuid.UUID
	for batch := 0; batch < maxActivityBatches; batch++ {
		rows, err := s.store.ActivityPage(ctx, tx, ws, customer, after, n+1)
		if err != nil {
			return ActivityPage{}, err
		}
		for i, r := range rows {
			hide, err := s.hiddenLink(ctx, tx, actor, r, seen)
			if err != nil {
				return ActivityPage{}, err
			}
			lv, hideLink, err := s.linkViewOf(ctx, tx, actor, r, may, counts, seenIssue)
			if err != nil {
				return ActivityPage{}, err
			}
			if hide || hideLink || hidesRequest(r, may) {
				continue
			}
			if len(p.Nodes) == n {
				p.PageInfo.HasNextPage = true
				return s.sealActivity(p, last, bind)
			}
			p.Nodes = append(p.Nodes, activityNode(r, may, lv))
			id := rows[i].ID
			last = &id
		}
		if len(rows) <= n {
			return s.sealActivity(p, last, bind) // raw rows exhausted
		}
		tail := rows[len(rows)-1]
		after = &ActivityPos{ID: tail.ID, At: tail.CreatedAt}
		last = &tail.ID
	}
	p.PageInfo.HasNextPage = true
	return s.sealActivity(p, last, bind)
}

func (s *Service) sealActivity(p ActivityPage, last *uuid.UUID, bind []byte) (ActivityPage, error) {
	if last == nil {
		return p, nil
	}
	if s.opt.Ring == nil {
		return ActivityPage{}, ErrNoCursorKey
	}
	tok, err := s.opt.Ring.Seal(activityPurpose, bind, cursorRaw(*last))
	p.PageInfo.EndCursor = &tok
	return p, err
}
