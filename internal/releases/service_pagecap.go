package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// KeyListPageCap is the workspace setting that caps `first` on listVersions and listVersionIssues. Its default is DefaultPageCap; the schema ceiling is MaxPageSize.
const KeyListPageCap settings.Key = "releases.list_page_cap"

// DefaultPageCap is the page cap when the setting cannot be read (fail to the default, never unlimited).
const DefaultPageCap = 100

// PageCap answers the largest `first` one workspace may ask for on a list.
type PageCap interface {
	Cap(ctx context.Context, q db.Querier, ws uuid.UUID) int
}

// SettingsPageCap reads KeyListPageCap through the settings service (tenant scoped, workspace scope).
type SettingsPageCap struct{ Settings settings.Service }

var _ PageCap = SettingsPageCap{}

// Cap is the resolved value clamped to 1..MaxPageSize; an unreadable or out-of-range value gives DefaultPageCap.
func (p SettingsPageCap) Cap(ctx context.Context, q db.Querier, ws uuid.UUID) int {
	if p.Settings == nil {
		return DefaultPageCap
	}
	n, err := settings.Get[int](ctx, p.Settings, q, ws, KeyListPageCap, settings.Context{})
	if err != nil || n < 1 || n > MaxPageSize {
		return DefaultPageCap
	}
	return n
}

// WithPageCap sets the provider of the page cap; nil keeps DefaultPageCap.
func (s *Versions) WithPageCap(p PageCap) *Versions {
	s.pageCap = p
	return s
}

func (s *Versions) capFor(ctx context.Context, q db.Querier, ws uuid.UUID) int {
	if s.pageCap == nil {
		return DefaultPageCap
	}
	return s.pageCap.Cap(ctx, q, ws)
}

// askedFirst is the first the caller sent, 0 when it was omitted: Request.Page() materializes 50, which could exceed a workspace cap below 50.
func askedFirst(r *router.Request, pg router.Pagination) int {
	if _, ok := r.Query["first"]; !ok {
		return 0
	}
	return *pg.First
}
