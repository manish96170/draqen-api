package cycles

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// MinCursorKey is the shortest accepted cursor signing key in bytes.
const MinCursorKey = 32

// PgStore implements Store over the cycles table. CursorKey signs list cursors (at least MinCursorKey bytes, the same on every API process,
// from the deployment's secret store); List fails closed with ErrNoCursorKey without it.
type PgStore struct{ CursorKey []byte }

var _ Store = PgStore{}

func scanCycle(row pgx.Row) (Cycle, error) {
	var c Cycle
	var unit, state string
	n := &c.Counters
	err := row.Scan(&c.ID, &c.WorkspaceID, &c.TeamID, &c.Number, &c.Name, &c.Description, &c.StartsAt, &c.EndsAt, &c.CooldownEndsAt, &c.CompletedAt,
		&c.CompletionUndoneAt, &c.AutoCreated, &c.ReviewDocumentID, &unit,
		&n.Scope, &n.Started, &n.Completed, &n.Canceled, &n.ScopeEstimate, &n.CompletedEstimate,
		&n.ScopeAdded, &n.ScopeRemoved, &n.CapacityTotal, &n.Restricted,
		&c.Version, &c.CreatedAt, &c.UpdatedAt, &c.ArchivedAt, &c.DeletedAt, &state)
	c.CapacityUnit, c.State = CapacityUnit(unit), State(state)
	return c, err
}

func (PgStore) Get(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Cycle, error) {
	c, err := scanCycle(q.QueryRow(ctx, sqlGet, ws, id, clock.From(ctx).Now()))
	return c, mapNoRows(err)
}

func (PgStore) Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Cycle, error) {
	c, err := scanCycle(q.QueryRow(ctx, sqlLock, ws, id, clock.From(ctx).Now()))
	return c, mapNoRows(err)
}

func (PgStore) NextNumber(ctx context.Context, q db.Querier, ws, team uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, sqlNextNumber, ws, team).Scan(&n)
	return n, err
}

func mapNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// mapWriteErr turns the constraint violations RULE-3 names into typed errors.
func mapWriteErr(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch {
	case pe.Code == "23P01":
		return ErrOverlap
	case pe.Code == "23505" && pe.ConstraintName == "cycles_team_id_number_key":
		return ErrNumberTaken
	}
	return err
}

func (s PgStore) Insert(ctx context.Context, q db.Querier, in NewCycle) (Cycle, error) {
	now := clock.From(ctx).Now()
	if in.CapacityUnit == "" {
		in.CapacityUnit = UnitPoints
	}
	_, err := q.Exec(ctx, sqlInsert, in.ID, in.WorkspaceID, in.TeamID, in.Number, in.Name, in.Description, in.StartsAt, in.EndsAt,
		in.CooldownEndsAt, in.AutoCreated, string(in.CapacityUnit), in.CreatedByID, now)
	if err != nil {
		return Cycle{}, mapWriteErr(err)
	}
	return s.Get(ctx, q, in.WorkspaceID, in.ID)
}

func (s PgStore) Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, p Patch) (Cycle, error) {
	var unit *string
	if p.CapacityUnit != nil {
		u := string(*p.CapacityUnit)
		unit = &u
	}
	tag, err := q.Exec(ctx, sqlUpdate, ws, id, expected, clock.From(ctx).Now(), p.Name, p.Description, p.StartsAt, p.EndsAt, p.CooldownEndsAt, unit, p.ClearName, p.ClearDescription)
	if err != nil {
		return Cycle{}, mapWriteErr(err)
	}
	if tag.RowsAffected() == 0 {
		if _, gerr := s.Get(ctx, q, ws, id); gerr != nil {
			return Cycle{}, gerr
		}
		return Cycle{}, ErrVersionConflict
	}
	return s.Get(ctx, q, ws, id)
}
