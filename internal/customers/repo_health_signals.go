package customers

import (
	"context"
	"encoding/json"
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// loadSignals runs the four GROUP BY queries for a batch of customers (no per-customer query). A source error fails the batch.
func loadSignals(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID, since, mid time.Time) (map[uuid.UUID]*HealthInputs, error) {
	out := map[uuid.UUID]*HealthInputs{}
	get := func(id uuid.UUID) *HealthInputs {
		if out[id] == nil {
			out[id] = &HealthInputs{}
		}
		return out[id]
	}
	if err := scanSignal(ctx, q, sqlSigEscalations, []any{ws, ids}, false, func(id uuid.UUID, a, _ int64) { get(id).Escalations = a }); err != nil {
		return nil, err
	}
	if err := scanSignal(ctx, q, sqlSigBreaches, []any{ws, ids, since}, false, func(id uuid.UUID, a, _ int64) { get(id).Breaches = a }); err != nil {
		return nil, err
	}
	if err := scanSignal(ctx, q, sqlSigCSAT, []any{ws, ids, since}, true, func(id uuid.UUID, a, b int64) { in := get(id); in.CSATAvg, in.CSATCount = avgOf(a, b), b }); err != nil {
		return nil, err
	}
	if err := scanSignal(ctx, q, sqlSigTrend, []any{ws, ids, since, mid}, true, func(id uuid.UUID, a, b int64) { in := get(id); in.Recent, in.Prior = a, b }); err != nil {
		return nil, err
	}
	return out, nil
}

func avgOf(sum, n int64) *big.Rat {
	if n <= 0 {
		return nil
	}
	return big.NewRat(sum, n)
}

// healthRecord is one row of the set-based save.
type healthRecord struct {
	ID      uuid.UUID       `json:"id"`
	Score   *int            `json:"score"`
	Band    *string         `json:"band"`
	Signals json.RawMessage `json:"signals"`
	Crossed bool            `json:"crossed"`
}

func saveHealth(ctx context.Context, q db.Querier, ws uuid.UUID, recs []healthRecord, at time.Time) error {
	raw, err := json.Marshal(recs)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, sqlHealthSave, ws, string(raw), at)
	return err
}

func clearUnscoreable(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) error {
	_, err := q.Exec(ctx, sqlHealthClearUnscoreable, ws, ids)
	return err
}

// clearHealth nulls the four health_* columns of the locked ids.
func clearHealth(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) error {
	_, err := q.Exec(ctx, sqlHealthClear, ws, ids)
	return err
}

type storedHealth struct {
	Signals    []byte
	Score      *int
	Band       *string
	ComputedAt *time.Time
}

func loadStoredHealth(ctx context.Context, q db.Querier, ws, id uuid.UUID) (s storedHealth, err error) {
	err = q.QueryRow(ctx, sqlHealthSignals, ws, id).Scan(&s.Signals, &s.Score, &s.Band, &s.ComputedAt)
	return s, err
}

func scanSignal(ctx context.Context, q db.Querier, sql string, args []any, two bool, set func(id uuid.UUID, a, b int64)) error {
	rs, err := q.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		var id uuid.UUID
		var a, b int64
		if two {
			err = rs.Scan(&id, &a, &b)
		} else {
			err = rs.Scan(&id, &a)
		}
		if err != nil {
			return err
		}
		set(id, a, b)
	}
	return rs.Err()
}
