package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// linkViewOf decides what the feed shows of a customer_request.linked or unlinked event for an actor with customer_request.read: the WHOLE row (event, request id, count)
// is suppressed (hide) when the issue it concerns cannot be read (the composed issue.read decision, which fails closed without the L1b provider, and an unreadable
// payload): otherwise the event would let a reader correlate it with a readable request whose visible issue list is empty. previous_issue_id has its OWN decision
// (dropped when that issue is unreadable, the event stays); demand_count only under an unrestricted request-read plan (counts).
func (s *Service) linkViewOf(ctx context.Context, tx db.Querier, actor reqctx.Actor, r ActivityRow, mayRequests, counts bool, seen map[uuid.UUID]bool) (lv linkView, hide bool, err error) {
	if r.EventType != evRequestLinked && r.EventType != evRequestUnlinked || !mayRequests {
		return linkView{}, false, nil
	}
	var body struct {
		Issue uuid.UUID  `json:"issue_id"`
		Prev  *uuid.UUID `json:"previous_issue_id"`
	}
	if json.Unmarshal(r.Payload, &body) != nil || body.Issue == uuid.Nil {
		return lv, true, nil
	}
	if lv.issue, err = s.readableCached(ctx, tx, actor, body.Issue, seen); err != nil || !lv.issue {
		return lv, true, err
	}
	lv.counts, lv.prev = counts, true
	if body.Prev != nil && *body.Prev != uuid.Nil {
		lv.prev, err = s.readableCached(ctx, tx, actor, *body.Prev, seen)
	}
	return lv, false, err
}

func (s *Service) readableCached(ctx context.Context, tx db.Querier, actor reqctx.Actor, issue uuid.UUID, seen map[uuid.UUID]bool) (bool, error) {
	if ok, known := seen[issue]; known {
		return ok, nil
	}
	ok, err := s.issueReadable(ctx, tx, actor, issue)
	if err == nil {
		seen[issue] = ok
	}
	return ok, err
}

func (s *Service) issueReadable(ctx context.Context, tx db.Querier, actor reqctx.Actor, issue uuid.UUID) (bool, error) {
	_, ok, err := s.store.IssueVisibleRead(ctx, tx, s.vis, actor, actor.WorkspaceID, issue.String())
	return ok, err
}
