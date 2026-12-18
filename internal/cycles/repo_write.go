package cycles

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// LockTeam serialises the writers of one team's cycles (RULE-3); the lock ends with the transaction.
func (PgStore) LockTeam(ctx context.Context, q db.Querier, team uuid.UUID) error {
	_, err := q.Exec(ctx, sqlLockTeam, team.String())
	return err
}

func (PgStore) FindOverlap(ctx context.Context, q db.Querier, ws, team uuid.UUID, from, to time.Time, except uuid.UUID) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, sqlFindOverlap, ws, team, from, to, except).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

func (PgStore) IssueCount(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, sqlIssueCount, ws, id).Scan(&n)
	return n, err
}

func (PgStore) SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID) error {
	tag, err := q.Exec(ctx, sqlSoftDelete, ws, id, clock.From(ctx).Now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// TeamVisible reports whether team is visible to user: a private team only to its members.
func (PgStore) TeamVisible(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, sqlTeamVisible, ws, user, team).Scan(&ok)
	return ok, err
}

// InsertNumbered runs Insert between a savepoint and its release; on ErrNumberTaken it rolls back to the savepoint so the transaction stays usable.
func (s PgStore) InsertNumbered(ctx context.Context, q db.Querier, in NewCycle) (Cycle, error) {
	if _, err := q.Exec(ctx, sqlSavepoint); err != nil {
		return Cycle{}, err
	}
	c, err := s.Insert(ctx, q, in)
	if errors.Is(err, ErrNumberTaken) {
		if _, rerr := q.Exec(ctx, sqlRollbackTo); rerr != nil {
			return Cycle{}, rerr
		}
		return Cycle{}, err
	}
	if err != nil {
		return Cycle{}, err
	}
	_, err = q.Exec(ctx, sqlRelease)
	return c, err
}
