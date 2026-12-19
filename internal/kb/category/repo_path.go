// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (PgStore) PathsAmong(ctx context.Context, q db.Querier, ws uuid.UUID, language string, cands []string, self uuid.UUID) (map[string]bool, error) {
	rows, err := q.Query(ctx, sqlPathsAmong, ws, language, cands, self)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var p string
		if err = rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rows.Err()
}

func (PgStore) Descendants(ctx context.Context, q db.Querier, ws uuid.UUID, language, path string) ([]kb.Category, error) {
	rows, err := q.Query(ctx, sqlDescendants, ws, language, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kb.Category
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (PgStore) Siblings(ctx context.Context, q db.Querier, ws uuid.UUID, language string, parent *uuid.UUID, except uuid.UUID) ([]Sibling, error) {
	rows, err := q.Query(ctx, sqlSiblings, ws, language, parent, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sibling
	for rows.Next() {
		var s Sibling
		if err = rows.Scan(&s.ID, &s.Key); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Rewrite sets path and depth of the given rows and bumps their version; it returns the new version of each id.
func (PgStore) Rewrite(ctx context.Context, q db.Querier, ws uuid.UUID, changes []Change) (map[uuid.UUID]int, error) {
	ids, paths, depths := make([]uuid.UUID, len(changes)), make([]string, len(changes)), make([]int, len(changes))
	for i, c := range changes {
		ids[i], paths[i], depths[i] = c.ID, c.NewPath, c.NewDepth
	}
	rows, err := q.Query(ctx, sqlRewrite, ws, ids, paths, depths)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int{}
	for rows.Next() {
		var id uuid.UUID
		var v int
		if err = rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// Redirect upserts the redirects old path -> category and drops those that start at a path that is live again.
func (PgStore) Redirect(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string, ids []uuid.UUID, live []string) error {
	if _, err := q.Exec(ctx, sqlRedirectDrop, ws, language, live); err != nil {
		return err
	}
	_, err := q.Exec(ctx, sqlRedirectUpsert, ws, language, paths, ids)
	return err
}

// DropRedirects removes the redirects that start at a path that is live (a live path always wins).
func (PgStore) DropRedirects(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string) error {
	_, err := q.Exec(ctx, sqlRedirectDrop, ws, language, paths)
	return err
}

// DropTargetRedirects removes the redirects that point at a deleted category.
func (PgStore) DropTargetRedirects(ctx context.Context, q db.Querier, ws, id uuid.UUID) error {
	_, err := q.Exec(ctx, sqlDropTarget, ws, id)
	return err
}
