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
		&d.AuthorID, &d.ChangeNote, &d.Title, &d.Summary, &body, &d.Body.Text, &d.CategoryID, &aud, &d.MachineTranslated, &d.ReviewedHuman, &d.CreatedAt, &d.ReviewCurrent)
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
