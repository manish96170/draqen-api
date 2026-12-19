package article

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// cursorPurpose is the HKDF purpose of the article list cursors (a cursor of another list never verifies here).
const cursorPurpose = "kb.articles"

// orders are the order_by values of the contract; every order ends with the id as tie-break and runs in one direction.
var orders = map[string]Order{
	"updated_at":    {Name: "updated_at", Expr: "a.updated_at", Cast: "timestamptz", Desc: true},
	"published_at":  {Name: "published_at", Expr: "coalesce(a.published_at, '-infinity'::timestamptz)", Cast: "timestamptz", Desc: true},
	"title":         {Name: "title", Expr: "a.title", Cast: "text"},
	"view_count":    {Name: "view_count", Expr: "a.view_count", Cast: "bigint", Desc: true},
	"helpful_no":    {Name: "helpful_no", Expr: "a.helpful_no", Cast: "int", Desc: true},
	"review_due_at": {Name: "review_due_at", Expr: "coalesce(a.review_due_at, 'infinity'::timestamptz)", Cast: "timestamptz"},
}

// List is listKbArticles: the authoring list. An internal author (kb.author, kb.review or kb.publish with kb.read.internal) sees every status of
// the live articles (deleted ones only with include_deleted); every other reader gets only what the audience predicate lets through
// (published, readable audience and category chain, scopes), with the Viewer derived from the actor. Pages are keyset pages: First rows after a
// sealed cursor that is bound to the workspace, the viewer class, the order and the filters.
func (s *Service) List(ctx context.Context, actor reqctx.Actor, q ListQuery) (page Page, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return page, err
	}
	spec, err := s.spec(ctx, q)
	if err != nil {
		return page, err
	}
	ctx = reqctx.WithActor(ctx, actor)
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) error {
		if err := s.requireAny(ctx, actor, authz.Scope{}, AtomRead, AtomReadInternal, AtomAuthor, AtomReview, AtomPublish); err != nil {
			return err
		}
		w, err := s.viewerOf(ctx, tx, actor, q.Language)
		if err != nil {
			return err
		}
		bind := bindOf(ws, w, spec)
		if spec.After, err = s.open(q.After, bind); err != nil {
			return err
		}
		rows, sorts, err := s.store.List(ctx, tx, ws, w.v, w.author, spec)
		if err != nil {
			return err
		}
		page, err = s.page(rows, sorts, spec, bind)
		return err
	})
	return page, err
}

// spec validates the query: page size, order, enums and lengths.
func (s *Service) spec(ctx context.Context, q ListQuery) (ListSpec, error) {
	var f fields
	n := q.First
	switch {
	case n == 0:
		n = DefaultPageSize
	case n < 0 || n > MaxPageSize:
		f.add("first", "invalid", "Between 1 and 250.")
	}
	if q.OrderBy == "" {
		q.OrderBy = "updated_at"
	}
	o, ok := orders[q.OrderBy]
	if !ok {
		f.add("order_by", "invalid", "Unknown order.")
	}
	for _, st := range q.Statuses {
		if st != kb.StatusDraft && st != kb.StatusInReview && st != kb.StatusPublished && st != kb.StatusArchived {
			f.add("status", "invalid", "Unknown status.")
		}
	}
	if q.Audience != "" && !q.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	enum(&f, "draft_state", q.DraftState, "none", "draft", "in_review", "approved", "changes_requested")
	enum(&f, "review_due", q.ReviewDue, "overdue", "next_30d")
	if len(q.Q) > MaxQueryLen || len(q.Tag) > 255 || len(q.Language) > MaxLanguageLen || len(q.NeedsTranslationTo) > 255 {
		f.add("q", "too_long", "Too long.")
	}
	if err := f.err(); err != nil {
		return ListSpec{}, err
	}
	return ListSpec{Query: q, Order: o, Limit: n + 1, Now: clock.From(ctx).Now()}, nil
}

func enum(f *fields, path, v string, allowed ...string) {
	if v == "" {
		return
	}
	for _, a := range allowed {
		if v == a {
			return
		}
	}
	f.add(path, "invalid", "Unknown value.")
}

type cursorBody struct {
	S string    `json:"s"`
	I uuid.UUID `json:"i"`
}

// bindOf is what a cursor is valid for: workspace, the viewer class (so a cursor never moves to another reader), order and filters.
func bindOf(ws uuid.UUID, w viewer, spec ListSpec) []byte {
	q := spec.Query
	q.First, q.After = 0, ""
	h := sha256.Sum256([]byte(fmt.Sprintf("%+v", q)))
	cust := ""
	if w.v.CustomerID != nil {
		cust = w.v.CustomerID.String()
	}
	return []byte(fmt.Sprintf("%s|%s|%s|%t|%t|%s|%s", ws, w.v.MemberType, cust, w.author, w.v.CanReadInternal, spec.Order.Name, hex.EncodeToString(h[:8])))
}

func (s *Service) open(token string, bind []byte) (*Cursor, error) {
	if token == "" {
		return nil, nil
	}
	if s.ring == nil {
		return nil, ErrNoCursorKey
	}
	raw, err := s.ring.Open(cursorPurpose, bind, token)
	var c cursorBody
	if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil {
		return nil, BadCursor()
	}
	return &Cursor{Sort: c.S, ID: c.I}, nil
}

func (s *Service) page(rows []Summary, sorts []string, spec ListSpec, bind []byte) (Page, error) {
	n := spec.Limit - 1
	var p Page
	if len(rows) > n {
		rows, sorts, p.HasNext = rows[:n], sorts[:n], true
	}
	p.Nodes = rows
	if len(rows) == 0 {
		return p, nil
	}
	if s.ring == nil {
		return p, ErrNoCursorKey
	}
	b, _ := json.Marshal(cursorBody{S: sorts[len(rows)-1], I: rows[len(rows)-1].ID})
	tok, err := s.ring.Seal(cursorPurpose, bind, b)
	p.EndCursor = tok
	return p, err
}
