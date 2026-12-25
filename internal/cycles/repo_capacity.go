package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (PgCapacity) Eligible(ctx context.Context, q db.Querier, ws, team uuid.UUID, users []uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := q.Query(ctx, sqlCapacityEligible, ws, team, users, clock.From(ctx).Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var u uuid.UUID
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out[u] = true
	}
	return out, rows.Err()
}

func (PgCapacity) Count(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, sqlCapacityCount, ws, cycle).Scan(&n)
	return n, err
}

func (PgCapacity) Current(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, users []uuid.UUID) (map[uuid.UUID]CapacityRow, error) {
	rs, err := q.Query(ctx, sqlCapacityCurrent, ws, cycle, users)
	if err != nil {
		return nil, err
	}
	rows, err := scanCapacity(rs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]CapacityRow, len(rows))
	for _, r := range rows {
		out[r.UserID] = r
	}
	return out, nil
}

// Upsert writes the rows in one statement; the caller holds the lock of the cycle and has validated every row, so the statement is all or nothing.
func (PgCapacity) Upsert(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, unit CapacityUnit, setBy *uuid.UUID, rows []CapacityRow) (map[uuid.UUID]uuid.UUID, error) {
	n := len(rows)
	ids, users, caps, avail, off, notes := make([]uuid.UUID, n), make([]uuid.UUID, n), make([]float64, n), make([]int32, n), make([]float64, n), make([]string, n)
	for i, r := range rows {
		ids[i], users[i], caps[i], avail[i], off[i] = r.ID, r.UserID, r.Capacity, int32(r.Availability), r.TimeOffDays
		if r.Note != nil {
			notes[i] = *r.Note
		}
	}
	rs, err := q.Query(ctx, sqlCapacityUpsert, ws, cycle, string(unit), setBy, ids, users, caps, avail, off, notes)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := make(map[uuid.UUID]uuid.UUID, n)
	for rs.Next() {
		var id, user uuid.UUID
		if err := rs.Scan(&id, &user); err != nil {
			return nil, err
		}
		out[user] = id
	}
	return out, rs.Err()
}

func (PgCapacity) RefreshTotal(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) error {
	_, err := q.Exec(ctx, sqlCapacityTotal, ws, cycle)
	return err
}

func (PgCapacity) Previous(ctx context.Context, q db.Querier, ws, team uuid.UUID, number int) (uuid.UUID, bool, error) {
	rows, err := q.Query(ctx, sqlCapacityPrevious, ws, team, number)
	if err != nil {
		return uuid.Nil, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return uuid.Nil, false, rows.Err()
	}
	var id uuid.UUID
	err = rows.Scan(&id)
	return id, err == nil, err
}

func (PgCapacity) Source(ctx context.Context, q db.Querier, ws, from, team uuid.UUID, limit int) ([]CapacityRow, error) {
	rs, err := q.Query(ctx, sqlCapacitySource, ws, from, team, limit)
	if err != nil {
		return nil, err
	}
	return scanCapacity(rs)
}

func (PgCapacity) InsertCopied(ctx context.Context, q db.Querier, ws, to uuid.UUID, unit CapacityUnit, rows []CapacityRow) (int, error) {
	n := len(rows)
	ids, users, caps, avail := make([]uuid.UUID, n), make([]uuid.UUID, n), make([]float64, n), make([]int32, n)
	for i, r := range rows {
		ids[i], users[i], caps[i], avail[i] = r.ID, r.UserID, r.Capacity, int32(r.Availability)
	}
	tag, err := q.Exec(ctx, sqlCapacityCopy, ws, to, string(unit), ids, users, caps, avail)
	return int(tag.RowsAffected()), err
}
