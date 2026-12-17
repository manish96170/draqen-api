package category

import (
	"context"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// List is listKbCategories: the flat tree the viewer may read, sorted by sort_key (visibility.Category decides what is readable). The
// contract does not paginate it (at most MaxListNodes), so there is no cursor.
func (s *Service) List(ctx context.Context, actor reqctx.Actor, v visibility.Viewer, q ListQuery) (out []kb.Category, err error) {
	if err = s.authz.Require(ctx, actor, AtomRead, authz.Scope{}, false); err != nil {
		return nil, err
	}
	ws, err := wsOf(actor)
	if err != nil {
		return nil, err
	}
	if q.Audience != "" && !q.Audience.Valid() {
		return nil, fieldErr("audience", "invalid", "Unknown audience.")
	}
	err = s.db.Read(ctx, func(ctx context.Context, tx db.Querier) (err error) {
		out, err = s.store.List(ctx, tx, ws, v, q)
		return err
	})
	return out, err
}
