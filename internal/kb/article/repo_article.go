// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgStore implements Store over the article tables. Every call runs on the querier of a tenant transaction.
type PgStore struct{}

var _ Store = PgStore{}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return kb.NotFound("article")
	}
	return err
}

func scanHead(row pgx.Row) (Article, error) {
	var a Article
	var aud, st string
	var body []byte
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.CategoryID, &a.TranslationGroupID, &a.Language, &a.Slug, &aud, &st, &a.Title, &a.Summary, &a.Tags,
		&a.Version, &a.PublishedAt, &a.DeletedAt, &a.CreatedAt, &a.UpdatedAt, &a.ArchivedAt, &a.CreatedByID, &a.OwnerID, &a.ReviewDueAt,
		&a.ScheduledPublishAt, &a.IsMachineTranslatedDraft, &a.ViewCount, &a.HelpfulYes, &a.HelpfulNo, &a.ETag, &a.PublishedVersionID,
		&a.DraftVersionID, &body, &a.Body.Text, &a.CategoryPath)
	a.Audience, a.Status = kb.Audience(aud), kb.Status(st)
	a.Body.JSON = body
	if len(body) == 0 {
		a.Body.JSON = emptyBody.JSON
	}
	a.Path = pathOf(a.CategoryPath, a.Slug)
	a.ResolvedLanguage = a.Language
	return a, err
}

func scanDraft(row pgx.Row) (*Draft, error) {
	var d Draft
	var aud string
	var body []byte
	err := row.Scan(&d.VersionID, &d.ArticleID, &d.WorkspaceID, &d.VersionNo, &d.State, &d.ReviewState, &d.ReviewComment, &d.ReviewerID,
		&d.AuthorID, &d.ChangeNote, &d.Title, &d.Summary, &body, &d.Body.Text, &d.CategoryID, &aud, &d.MachineTranslated, &d.ReviewedHuman, &d.CreatedAt)
	d.Audience, d.Body.JSON = kb.Audience(aud), body
	return &d, err
}

// readDraft loads the working draft version of an article; nil when it has none.
func readDraft(ctx context.Context, q db.Querier, ws uuid.UUID, version *uuid.UUID) (*Draft, error) {
	if version == nil {
		return nil, nil
	}
	d, err := scanDraft(q.QueryRow(ctx, sqlDraft, ws, *version))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (PgStore) DefaultLanguage(ctx context.Context, q db.Querier, ws uuid.UUID) (l string, err error) {
	err = q.QueryRow(ctx, sqlDefaultLanguage, ws).Scan(&l)
	return l, err
}

func (PgStore) Tier(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (t *uuid.UUID, err error) {
	err = q.QueryRow(ctx, sqlTier, ws, customer).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func (PgStore) PeekArticle(ctx context.Context, q db.Querier, ws, id uuid.UUID) (p Peek, err error) {
	err = q.QueryRow(ctx, sqlPeek, ws, id).Scan(&p.CategoryID, &p.Language)
	return p, missing(err)
}

func (PgStore) LockPaths(ctx context.Context, q db.Querier, ws uuid.UUID, language string) error {
	_, err := q.Exec(ctx, sqlLock, "kbcat:"+ws.String()+":"+language)
	return err
}

// LockChain share-locks the ancestors of ids root to leaf in one statement.
func (PgStore) LockChain(ctx context.Context, q db.Querier, ws uuid.UUID, ids ...uuid.UUID) error {
	rows, err := q.Query(ctx, sqlLockChain, ws, ids)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

func (PgStore) Chain(ctx context.Context, q db.Querier, ws, id uuid.UUID) ([]ChainNode, error) {
	rows, err := q.Query(ctx, sqlChain, ws, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChainNode
	for rows.Next() {
		var n ChainNode
		var a string
		if err = rows.Scan(&n.ID, &a, &n.Hidden, &n.Deleted, &n.Path, &n.Language); err != nil {
			return nil, err
		}
		n.Audience = kb.Audience(a)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (PgStore) SlugsTaken(ctx context.Context, q db.Querier, ws uuid.UUID, language string, category *uuid.UUID, self uuid.UUID, cands []string) (map[string]bool, error) {
	rows, err := q.Query(ctx, sqlSlugsTaken, ws, language, cands, self, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			return nil, err
		}
		out[s] = true
	}
	return out, rows.Err()
}

func (PgStore) GroupState(ctx context.Context, q db.Querier, ws, group uuid.UUID, language string) (exists, taken bool, err error) {
	err = q.QueryRow(ctx, sqlGroupState, ws, group, language).Scan(&exists, &taken)
	return
}

func (PgStore) InsertGroup(ctx context.Context, q db.Querier, ws, id uuid.UUID, language string) error {
	_, err := q.Exec(ctx, sqlInsertGroup, id, ws, language)
	return err
}

func (PgStore) GetForUpdate(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Article, error) {
	a, err := scanHead(q.QueryRow(ctx, sqlGetLock, ws, id))
	if err != nil {
		return a, missing(err)
	}
	a.Draft, err = readDraft(ctx, q, ws, a.DraftVersionID)
	return a, err
}

func (PgStore) InsertHead(ctx context.Context, q db.Querier, a Article, createdBy string) (bool, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, sqlInsertHead, a.ID, a.WorkspaceID, createdBy, a.CreatedByID, a.CategoryID, a.TranslationGroupID, a.Language, a.Slug,
		string(a.Audience), a.Title, a.Summary, string(a.Body.JSON), a.Body.Text, a.Tags, kb.SearchConfigFor(a.Language), a.DraftVersionID, a.OwnerID, a.ETag).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (PgStore) InsertVersion(ctx context.Context, q db.Querier, d Draft) error {
	_, err := q.Exec(ctx, sqlInsertVersion, d.VersionID, d.WorkspaceID, d.ArticleID, d.Title, d.Summary, string(d.Body.JSON), d.Body.Text, d.CategoryID,
		string(d.Audience), d.AuthorID, d.ChangeNote, d.MachineTranslated, d.ReviewedHuman)
	return err
}

func (PgStore) SetDraft(ctx context.Context, q db.Querier, ws, article, version uuid.UUID) error {
	_, err := q.Exec(ctx, sqlSetDraft, ws, article, version)
	return err
}

func (PgStore) UpdateHead(ctx context.Context, q db.Querier, a Article) (v int, err error) {
	err = q.QueryRow(ctx, sqlUpdateHead, a.WorkspaceID, a.ID, a.CategoryID, string(a.Audience), a.Slug, a.Title, a.Summary, a.Tags, a.OwnerID,
		a.ReviewDueAt, string(a.Body.JSON), a.Body.Text, a.ETag).Scan(&v)
	return v, missing(err)
}

func (PgStore) UpdateDraft(ctx context.Context, q db.Querier, d Draft, resetReview bool) error {
	_, err := q.Exec(ctx, sqlUpdateDraft, d.WorkspaceID, d.VersionID, d.Title, d.Summary, string(d.Body.JSON), d.Body.Text, d.CategoryID,
		string(d.Audience), d.AuthorID, resetReview)
	return err
}

func (PgStore) SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (v int, err error) {
	err = q.QueryRow(ctx, sqlSoftDelete, ws, id, at).Scan(&v)
	return v, missing(err)
}

func (PgStore) Undelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, slug string) (v int, err error) {
	err = q.QueryRow(ctx, sqlUndelete, ws, id, slug).Scan(&v)
	return v, missing(err)
}

func (PgStore) DropRedirects(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string) error {
	_, err := q.Exec(ctx, sqlRedirectDrop, ws, language, paths)
	return err
}

func (PgStore) Redirect(ctx context.Context, q db.Querier, ws uuid.UUID, language, oldPath string, article uuid.UUID) error {
	_, err := q.Exec(ctx, sqlRedirectUpsert, ws, language, oldPath, article)
	return err
}
