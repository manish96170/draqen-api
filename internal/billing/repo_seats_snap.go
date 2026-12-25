package billing

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

func (PgSeatStore) PeakBetween(ctx context.Context, ws uuid.UUID, from, to time.Time) (Seats, error) {
	q, err := seatQ(ctx)
	if err != nil {
		return 0, err
	}
	var p int64
	err = q.QueryRow(ctx, sqlSeatPeakBetween, ws, from, to).Scan(&p)
	return Seats(p), err
}

func (PgSeatStore) PutSnapshot(ctx context.Context, s Snapshot) error {
	q, err := seatQ(ctx)
	if err != nil {
		return err
	}
	var weights any
	if s.Weights != nil {
		b, err := json.Marshal(s.Weights)
		if err != nil {
			return err
		}
		weights = string(b)
	}
	_, err = q.Exec(ctx, sqlSeatSnapshotPut, s.Workspace, s.Day.UTC(), s.Counts.Internal,
		s.Counts.Customer, s.Counts.Guest, s.Counts.Suspended, s.Counts.Excluded, int64(s.Billable), int64(s.Peak), s.Policy, weights, s.PolicyChanged)
	return err
}

func (PgSeatStore) Snapshots(ctx context.Context, ws uuid.UUID, from, to time.Time) ([]SnapDay, error) {
	q, err := seatQ(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, sqlSeatSnapshotsBetween, ws, from.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SnapDay
	for rows.Next() {
		var d SnapDay
		var eod, peak int64
		if err := rows.Scan(&d.Day, &eod, &peak); err != nil {
			return nil, err
		}
		d.Day, d.EOD, d.Peak = d.Day.UTC(), Seats(eod), Seats(peak)
		out = append(out, d)
	}
	return out, rows.Err()
}

func nilUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

func nilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nilInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func nilDay(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func derefUUID(u *uuid.UUID) uuid.UUID {
	if u == nil {
		return uuid.Nil
	}
	return *u
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
