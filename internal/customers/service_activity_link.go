package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// linkViewOf decides what the feed shows of a customer_request.linked or unlinked event: demand_count only under an unrestricted request-read plan (counts), and the
// issue ids only when the actor can read that issue (the composed issue.read decision, which fails closed without the L1b provider: the ids are then dropped). The event itself (type, time, actor) always stays.
func (s *Service) linkViewOf(ctx context.Context, tx db.Querier, actor reqctx.Actor, r ActivityRow, mayRequests, counts bool, seen map[uuid.UUID]bool) (linkView, error) {
	if r.EventType != evRequestLinked && r.EventType != evRequestUnlinked || !mayRequests {
		return linkView{}, nil
	}
	lv := linkView{counts: counts}
	var body struct {
		Issue uuid.UUID `json:"issue_id"`
	}
	if json.Unmarshal(r.Payload, &body) != nil || body.Issue == uuid.Nil {
		return lv, nil
	}
	ok, known := seen[body.Issue]
	if !known {
		var err error
		if ok, err = s.issueReadable(ctx, tx, actor, body.Issue); err != nil {
			return lv, err
		}
		seen[body.Issue] = ok
	}
	lv.issue = ok
	return lv, nil
}

func (s *Service) issueReadable(ctx context.Context, tx db.Querier, actor reqctx.Actor, issue uuid.UUID) (bool, error) {
	_, ok, err := s.store.IssueVisibleRead(ctx, tx, s.vis, actor, actor.WorkspaceID, issue.String())
	return ok, err
}
