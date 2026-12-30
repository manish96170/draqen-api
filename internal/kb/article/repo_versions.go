// kb:authoring

package article

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func scanVersion(row pgx.Row, withBody bool) (Version, error) {
	var v Version
	var aud string
	dst := []any{&v.ID, &v.VersionNo, &v.State, &v.Title, &v.Summary, &aud, &v.CategoryID, &v.AuthorID, &v.ReviewerID, &v.ReviewState,
		&v.ChangeNote, &v.MachineTranslated, &v.CreatedAt}
	var body []byte
	var b Body
	if withBody {
		dst = append(dst, &body, &b.Text)
	}
	if err := row.Scan(dst...); err != nil {
		return Version{}, err
	}
	v.Audience = kb.Audience(aud)
	if withBody {
		b.JSON = body
		if len(body) == 0 {
			b.JSON = emptyBody.JSON
		}
		v.Body = &b
	}
	return v, nil
}

func (PgStore) LiveArticle(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Article, error) {
	var a Article
	if err := q.QueryRow(ctx, sqlLiveArticle, ws, id).Scan(&a.ID, &a.CreatedByID, &a.OwnerID); err != nil {
		return Article{}, missing(err)
	}
	a.WorkspaceID = ws
	return a, nil
}

func (PgStore) ListVersions(ctx context.Context, q db.Querier, ws, article uuid.UUID, before, limit int) ([]Version, error) {
	var rows pgx.Rows
	var err error
	if before > 0 {
		rows, err = q.Query(ctx, sqlVersionsBefore, ws, article, limit, before)
	} else {
		rows, err = q.Query(ctx, sqlVersionsFirst, ws, article, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		v, err := scanVersion(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (PgStore) GetVersion(ctx context.Context, q db.Querier, ws, article uuid.UUID, no int) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, sqlVersionOne, ws, article, no), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, VersionNotFound()
	}
	return v, err
}

func (PgStore) InsertRestored(ctx context.Context, q db.Querier, ws, article, from, id uuid.UUID, author, category *uuid.UUID, audience kb.Audience, body Body) error {
	tag, err := q.Exec(ctx, sqlInsertRestored, ws, from, id, string(body.JSON), body.Text, category, string(audience), author, article)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return VersionNotFound()
	}
	return nil
}
