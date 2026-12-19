package article

import (
	"context"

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
		if ok, err := s.canRead(ctx, actor); err != nil || !ok {
			if err == nil {
				err = forbidden()
			}
			return err
		}
		w, err := s.viewerOf(ctx, tx, actor, q.Language)
		if err != nil {
			return err
		}
		if err = restrictFilters(w, spec.Query); err != nil {
			return err
		}
		if hiddenTag(w, spec.Query.Tag) {
			page = Page{}
			return nil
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
