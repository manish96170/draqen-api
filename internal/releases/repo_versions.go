package releases

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

// PgStore implements Store over versions and issue_versions. CursorKey signs list cursors (at least MinCursorKey bytes, the same on every API
// process, from the deployment's secret store); the lists fail closed with ErrNoCursorKey without it.
type PgStore struct{ CursorKey []byte }

var _ Store = PgStore{}

func scanVersion(row pgx.Row) (Version, error) {
	var v Version
	var scope, state string
	n := &v.Counters
	err := row.Scan(&v.ID, &v.WorkspaceID, &scope, &v.TeamID, &v.ProjectID, &v.ReleaseID, &v.Name, &v.Description, &state,
		&v.StartDate, &v.ReleaseDate, &v.ReleasedAt, &v.SortKey, &n.Issues, &n.Fixed, &n.Done, &n.Unresolved, &n.Restricted,
		&v.Origin, &v.Version, &v.CreatedAt, &v.UpdatedAt, &v.ArchivedAt, &v.DeletedAt)
	v.ScopeType, v.State = ScopeType(scope), State(state)
	return v, err
}

func mapNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// mapWriteErr turns the constraint violations RULE-22 names into typed errors: the unique name index and the scope foreign keys.
func mapWriteErr(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch {
	case pe.Code == "23505" && pe.ConstraintName == "ux_versions_name":
		return ErrNameTaken
	case pe.Code == "23503" && (pe.ConstraintName == "fk_versions_team_id" || pe.ConstraintName == "fk_versions_project_id"):
		return ErrScopeTarget
	}
	return err
}

func (PgStore) Get(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, sqlGet, ws, id))
	return v, mapNoRows(err)
}

func (PgStore) Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, sqlLock, ws, id))
	return v, mapNoRows(err)
}

func (s PgStore) Insert(ctx context.Context, q db.Querier, in NewVersion) (Version, error) {
	_, err := q.Exec(ctx, sqlInsert, in.ID, in.WorkspaceID, string(in.ScopeType), in.TeamID, in.ProjectID, in.Name, in.Description,
		in.StartDate, in.ReleaseDate, in.SortKey, in.CreatedByID, clock.From(ctx).Now())
	if err != nil {
		return Version{}, mapWriteErr(err)
	}
	return s.Get(ctx, q, in.WorkspaceID, in.ID)
}

func (s PgStore) Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, c Change) (Version, error) {
	var state *string
	if c.State != nil {
		st := string(*c.State)
		state = &st
	}
	tag, err := q.Exec(ctx, sqlUpdate, ws, id, expected, c.Name,
		c.Description.Set, c.Description.Val, c.StartDate.Set, c.StartDate.Val, c.ReleaseDate.Set, c.ReleaseDate.Val,
		state, c.ReleasedAt.Set, c.ReleasedAt.Val, c.ArchivedAt.Set, c.ArchivedAt.Val, c.SortKey)
	if err != nil {
		return Version{}, mapWriteErr(err)
	}
	if tag.RowsAffected() == 0 {
		if _, gerr := s.Get(ctx, q, ws, id); gerr != nil {
			return Version{}, gerr
		}
		return Version{}, ErrVersionConflict
	}
	return s.Get(ctx, q, ws, id)
}

func (PgStore) SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID) error {
	var published bool
	if err := q.QueryRow(ctx, sqlPublished, ws, id).Scan(&published); err != nil {
		return err
	}
	if published {
		return ErrReleasePublished
	}
	if _, err := q.Exec(ctx, sqlDropLinks, ws, id); err != nil {
		return err
	}
	_, err := q.Exec(ctx, sqlSoftDelete, ws, id, clock.From(ctx).Now())
	return err
}

// SortKeyBefore returns a fractional key between the live version before and its predecessor, or after the last live version when before is nil.
func (PgStore) SortKeyBefore(ctx context.Context, q db.Querier, ws uuid.UUID, before *uuid.UUID) (string, error) {
	if before == nil {
		var last string
		if err := q.QueryRow(ctx, sqlMaxKey, ws).Scan(&last); err != nil {
			return "", err
		}
		return fracindex.TryBetween(last, "")
	}
	var hi, lo string
	if err := q.QueryRow(ctx, sqlKeyOf, ws, *before).Scan(&hi); err != nil {
		return "", mapNoRows(err)
	}
	if err := q.QueryRow(ctx, sqlKeyBelow, ws, hi).Scan(&lo); err != nil {
		return "", err
	}
	return fracindex.TryBetween(lo, hi)
}

func (PgStore) ScopeMismatches(ctx context.Context, q db.Querier, ws, issueID uuid.UUID, versionIDs []uuid.UUID) (int, int, error) {
	var bad, found int
	err := q.QueryRow(ctx, sqlScope, ws, versionIDs, issueID).Scan(&bad, &found)
	return bad, found, err
}
