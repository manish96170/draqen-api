package customers

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const activityPurpose = "customers.activity"

// Groups is groupCustomers: counts by tier, owner, status or health_band over the customers the actor may read (the list's visibility, filter and
// archived switch; merged-away rows never). The gap "no tier" is a group with a null key.
func (s *Service) Groups(ctx context.Context, actor reqctx.Actor, q GroupQuery) (out GroupList, err error) {
	if _, err = wsOf(actor); err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if _, ok := groupExpr[q.GroupBy]; !ok {
		return out, fieldErr("group_by", "invalid", "One of tier, owner, status, health_band.")
	}
	if _, err = specOf(ListQuery{Filter: q.Filter}); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		out.Groups, err = s.store.Groups(ctx, tx, s.vis, actor, q)
		return err
	})
	return out, err
}

// Summary is getCustomerSummary: customer.read on the customer (the same read decision and identical 404 as getCustomer). The counters are computed
// live from the issues (RULE-70), not read from the cached columns, so the numbers equal what a recount gives. It holds no financial value. open_requests
// and linked_issue_count come from the customer's requests, so they need customer_request.read on the customer (the request list's decision); without it
// both keys are absent, not zero.
func (s *Service) Summary(ctx context.Context, actor reqctx.Actor, ref string) (out Summary, err error) {
	if _, err = wsOf(actor); err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		c, err := s.store.Get(ctx, tx, s.vis, actor, ref)
		if err != nil {
			return err
		}
		may, err := s.canReadRequest(ctx, actor, c.ID)
		if err != nil {
			return err
		}
		out, err = s.store.Summary(ctx, tx, s.vis, actor, c.WorkspaceID, c.ID, may)
		return err
	})
	return out, err
}

func activityBind(actor reqctx.Actor, ws, customer uuid.UUID) []byte {
	return []byte(actorKey(actor, false) + "|" + ws.String() + "|" + customer.String())
}

// NOTE (F14-U-05 scope): nothing writes customer_events yet. The feed is filled by an outbox consumer that belongs to a separate unit (data-model 06 s20: 05
// owns the store, "fed by an outbox consumer"); this unit builds the table and the read side only, and its tests insert rows as that consumer's stand-in.
// Activity is listCustomerActivity: the customer_events feed, newest first, keyset-paged. customer.read on the customer (identical 404). The cursor holds
// only the id of the last event and is bound to the workspace, the customer and the principal; its time is read from that row in the page's transaction.
func (s *Service) Activity(ctx context.Context, actor reqctx.Actor, q ActivityQuery) (out ActivityPage, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	n := q.First
	if n == 0 {
		n = DefaultPageSize
	}
	if q.Ref == "" || len(q.Ref) > 255 {
		return out, fieldErr("customer_id", "invalid", "A uuid or a slug.")
	}
	if n < 0 || n > MaxPageSize {
		return out, fieldErr("first", "invalid", "Between 1 and 250.")
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		c, err := s.store.Get(ctx, tx, s.vis, actor, q.Ref)
		if err != nil {
			return err
		}
		out, err = s.activityPage(ctx, tx, actor, ws, c.ID, q.After, n)
		return err
	})
	return out, err
}

func (s *Service) activityPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws, customer uuid.UUID, token string, n int) (ActivityPage, error) {
	bind := activityBind(actor, ws, customer)
	var after *ActivityPos
	if token != "" {
		if s.opt.Ring == nil {
			return ActivityPage{}, ErrNoCursorKey
		}
		raw, err := s.opt.Ring.Open(activityPurpose, bind, token)
		var c cursorBody
		if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil {
			return ActivityPage{}, BadCursor()
		}
		if after, err = s.pos(ctx, tx, ws, customer, c.I); err != nil {
			return ActivityPage{}, err
		}
	}
	rows, err := s.store.ActivityPage(ctx, tx, ws, customer, after, n+1)
	if err != nil {
		return ActivityPage{}, err
	}
	p := ActivityPage{Nodes: []ActivityNode{}}
	if len(rows) > n {
		rows, p.PageInfo.HasNextPage = rows[:n], true
	}
	may, err := s.mayReadRequests(ctx, actor, customer)
	if err != nil {
		return ActivityPage{}, err
	}
	seen := map[uuid.UUID]bool{}
	counts, err := s.unrestricted(ctx, actor, AtomRequestRead)
	if err != nil {
		return ActivityPage{}, err
	}
	seenIssue := map[uuid.UUID]bool{}
	for _, r := range rows {
		if hide, err := s.hiddenLink(ctx, tx, actor, r, seen); err != nil {
			return ActivityPage{}, err
		} else if hide {
			continue // filtered AFTER the keyset selection: the cursor below is the last raw row, so paging stays stable (a page may hold fewer than first nodes)
		}
		lv, hideLink, err := s.linkViewOf(ctx, tx, actor, r, may, counts, seenIssue)
		if err != nil {
			return ActivityPage{}, err
		}
		if hideLink {
			continue // an event about an issue the actor cannot read is absent (the cursor is the last raw row, as above)
		}
		p.Nodes = append(p.Nodes, activityNode(r, may, lv))
	}
	if len(rows) == 0 {
		return p, nil
	}
	if s.opt.Ring == nil {
		return ActivityPage{}, ErrNoCursorKey
	}
	raw, _ := json.Marshal(cursorBody{I: rows[len(rows)-1].ID})
	tok, err := s.opt.Ring.Seal(activityPurpose, bind, raw)
	p.PageInfo.EndCursor = &tok
	return p, err
}

func (s *Service) pos(ctx context.Context, tx db.Querier, ws, customer, id uuid.UUID) (*ActivityPos, error) {
	p, err := s.store.ActivityPos(ctx, tx, ws, customer, id)
	return &p, err
}
