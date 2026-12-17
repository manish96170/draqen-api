// kb:authoring

package category

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgStore implements Store over the category tables. Every call runs on the querier of a tenant transaction.
type PgStore struct{}

var _ Store = PgStore{}

func scanCategory(row pgx.Row) (kb.Category, error) {
	var c kb.Category
	var aud string
	err := row.Scan(&c.ID, &c.WorkspaceID, &c.ParentID, &c.TranslationGroupID, &c.Slug, &c.Language, &c.Name, &c.Description, &c.Icon, &aud,
		&c.SortKey, &c.Path, &c.Depth, &c.ArticleCount, &c.Version, &c.ArchivedAt, &c.DeletedAt, &c.CreatedAt, &c.UpdatedAt)
	c.Audience = kb.Audience(aud)
	return c, err
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return kb.NotFound("category")
	}
	return err
}

func (PgStore) DefaultLanguage(ctx context.Context, q db.Querier, ws uuid.UUID) (l string, err error) {
	err = q.QueryRow(ctx, sqlDefaultLanguage, ws).Scan(&l)
	return l, err
}

func (PgStore) Peek(ctx context.Context, q db.Querier, ws, id uuid.UUID) (l string, err error) {
	err = q.QueryRow(ctx, sqlPeek, ws, id).Scan(&l)
	return l, missing(err)
}

func (PgStore) LockPaths(ctx context.Context, q db.Querier, ws uuid.UUID, language string) error {
	_, err := q.Exec(ctx, sqlLock, "kbcat:"+ws.String()+":"+language)
	return err
}

func (PgStore) GetForUpdate(ctx context.Context, q db.Querier, ws, id uuid.UUID) (kb.Category, error) {
	c, err := scanCategory(q.QueryRow(ctx, sqlGetLock, ws, id))
	return c, missing(err)
}

func (PgStore) Insert(ctx context.Context, q db.Querier, c kb.Category) (kb.Category, bool, error) {
	out, err := scanCategory(q.QueryRow(ctx, sqlInsert, c.ID, c.WorkspaceID, c.ParentID, c.TranslationGroupID, c.Slug, c.Language, c.Name,
		c.Description, c.Icon, string(c.Audience), c.SortKey, c.Path, c.Depth))
	if errors.Is(err, pgx.ErrNoRows) {
		return kb.Category{}, false, nil
	}
	return out, err == nil, err
}

func (PgStore) Update(ctx context.Context, q db.Querier, c kb.Category) (kb.Category, error) {
	out, err := scanCategory(q.QueryRow(ctx, sqlUpdate, c.WorkspaceID, c.ID, c.ParentID, c.Slug, c.Name, c.Description, c.Icon, string(c.Audience),
		c.SortKey, c.Path, c.Depth))
	return out, missing(err)
}

func (PgStore) Empty(ctx context.Context, q db.Querier, ws, id uuid.UUID) (children, articles bool, err error) {
	err = q.QueryRow(ctx, sqlEmpty, ws, id).Scan(&children, &articles)
	return
}

func (PgStore) SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (v int, err error) {
	err = q.QueryRow(ctx, sqlSoftDelete, ws, id, at).Scan(&v)
	return v, missing(err)
}
