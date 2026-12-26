// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ PublishStore = PgStore{}

func version(ctx context.Context, q db.Querier, sql string, args ...any) (v int, err error) {
	err = q.QueryRow(ctx, sql, args...).Scan(&v)
	return v, missing(err)
}

func (PgStore) SetStatus(ctx context.Context, q db.Querier, ws, id uuid.UUID, status string) (int, error) {
	return version(ctx, q, sqlSetStatus, ws, id, status)
}

func (PgStore) RequestReview(ctx context.Context, q db.Querier, ws, v uuid.UUID, reviewer *uuid.UUID, note *string) error {
	_, err := q.Exec(ctx, sqlRequestReview, ws, v, reviewer, note)
	return err
}

func (PgStore) DecideReview(ctx context.Context, q db.Querier, ws, v uuid.UUID, state string, reviewer uuid.UUID, comment *string) error {
	_, err := q.Exec(ctx, sqlDecideReview, ws, v, state, reviewer, comment)
	return err
}

func (PgStore) ResetReview(ctx context.Context, q db.Querier, ws, v uuid.UUID) error {
	_, err := q.Exec(ctx, sqlResetReview, ws, v)
	return err
}

func (PgStore) Supersede(ctx context.Context, q db.Querier, ws, v uuid.UUID) error {
	_, err := q.Exec(ctx, sqlSupersede, ws, v)
	return err
}

func (PgStore) PublishVersion(ctx context.Context, q db.Querier, ws, v uuid.UUID, changeNote *string) error {
	_, err := q.Exec(ctx, sqlPublishVersion, ws, v, changeNote)
	return err
}

func (PgStore) CopyAsDraft(ctx context.Context, q db.Querier, ws, from, id uuid.UUID, author *uuid.UUID) error {
	_, err := q.Exec(ctx, sqlCopyAsDraft, ws, from, id, author)
	return err
}

func (PgStore) PublishHead(ctx context.Context, q db.Querier, w PublishWrite) (int, error) {
	return version(ctx, q, sqlPublishHead, w.Workspace, w.Article, w.Version, w.Now, w.ReviewDue, w.ETag)
}

func (PgStore) Demote(ctx context.Context, q db.Querier, ws, id uuid.UUID, status string, archivedAt *time.Time) (int, error) {
	return version(ctx, q, sqlDemote, ws, id, status, archivedAt)
}

func (PgStore) SetSchedule(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time, by *uuid.UUID) (int, error) {
	return version(ctx, q, sqlSetSchedule, ws, id, at, by)
}

func (PgStore) ClearSchedule(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error) {
	return version(ctx, q, sqlClearSchedule, ws, id)
}

func (PgStore) SetReviewDue(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (int, error) {
	return version(ctx, q, sqlSetReviewDue, ws, id, at)
}

func (PgStore) BumpSite(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlBumpSite, ws)
	return err
}
