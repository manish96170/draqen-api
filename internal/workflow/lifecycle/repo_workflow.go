package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	rowCols = `id, name_i18n, name_default, description_i18n, seed_key, version, published_version, created_at, updated_at, archived_at`
	sqlRow  = `-- name: LcRow :one
SELECT ` + rowCols + ` FROM workflows WHERE workspace_id = $1 AND id = $2`
	sqlRowLock = `-- name: LcRowLock :one
SELECT ` + rowCols + ` FROM workflows WHERE workspace_id = $1 AND id = $2 FOR UPDATE`
	sqlUsage = `-- name: LcUsage :one
SELECT
  (SELECT count(*) FROM (
    SELECT team_id FROM team_issue_types WHERE workspace_id = $1 AND workflow_id = $2 AND enabled
    UNION
    SELECT id FROM teams WHERE workspace_id = $1 AND default_workflow_id = $2 AND deleted_at IS NULL AND archived_at IS NULL) u),
  (SELECT count(DISTINCT issue_type_id) FROM team_issue_types WHERE workspace_id = $1 AND workflow_id = $2 AND enabled),
  (SELECT count(*) FROM issues i JOIN statuses s ON s.workspace_id = i.workspace_id AND s.id = i.status_id WHERE s.workspace_id = $1 AND s.workflow_id = $2)`
	sqlBindings = `-- name: LcBindings :one
SELECT (SELECT count(*) FROM team_issue_types WHERE workspace_id = $1 AND workflow_id = $2)
     + (SELECT count(*) FROM teams WHERE workspace_id = $1 AND default_workflow_id = $2 AND deleted_at IS NULL)`
	sqlSetArchived = `-- name: LcSetArchived :one
UPDATE workflows SET archived_at = $3, version = version + 1 WHERE workspace_id = $1 AND id = $2 RETURNING version`
)

// PgStore is the Store over workflows, team_issue_types, teams, issues, config_drafts and gate_types. RLS isolates the workspace; every statement
// also names it.
type PgStore struct{}

var _ Store = PgStore{}

func (PgStore) Row(ctx context.Context, q db.Querier, ws, wf uuid.UUID, lock bool) (Row, bool, error) {
	var r Row
	var name, descr []byte
	var err error
	if lock {
		err = q.QueryRow(ctx, sqlRowLock, ws, wf).Scan(&r.ID, &name, &r.NameDefault, &descr, &r.SeedKey, &r.Version, &r.PublishedVersion, &r.CreatedAt, &r.UpdatedAt, &r.ArchivedAt)
	} else {
		err = q.QueryRow(ctx, sqlRow, ws, wf).Scan(&r.ID, &name, &r.NameDefault, &descr, &r.SeedKey, &r.Version, &r.PublishedVersion, &r.CreatedAt, &r.UpdatedAt, &r.ArchivedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, false, nil
	}
	if err != nil {
		return Row{}, false, fmt.Errorf("lifecycle: read workflow: %w", err)
	}
	if r.NameI18n, err = jsonMap(name); err != nil {
		return Row{}, false, err
	}
	if r.DescriptionI18n, err = jsonMap(descr); err != nil {
		return Row{}, false, err
	}
	return r, true, nil
}

func (PgStore) Usage(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (Usage, error) {
	var u Usage
	if err := q.QueryRow(ctx, sqlUsage, ws, wf).Scan(&u.Teams, &u.IssueTypes, &u.Issues); err != nil {
		return Usage{}, fmt.Errorf("lifecycle: usage: %w", err)
	}
	return u, nil
}

func (PgStore) Bindings(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (int, error) {
	var n int
	if err := q.QueryRow(ctx, sqlBindings, ws, wf).Scan(&n); err != nil {
		return 0, fmt.Errorf("lifecycle: bindings: %w", err)
	}
	return n, nil
}

func (PgStore) SetArchived(ctx context.Context, q db.Querier, ws, wf uuid.UUID, at *time.Time) (int, error) {
	var v int
	if err := q.QueryRow(ctx, sqlSetArchived, ws, wf, at).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}
