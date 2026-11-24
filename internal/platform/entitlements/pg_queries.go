package entitlements

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func features(ctx context.Context, tx db.Tx) ([]Feature, error) {
	rows, done, err := query(ctx, tx, `SELECT key, kind, default_value, aliases FROM feature_registry ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer done()
	var out []Feature
	for rows.Next() {
		var f Feature
		var def []byte
		if err := rows.Scan(&f.Key, &f.Kind, &def, &f.Aliases); err != nil {
			return nil, err
		}
		f.Default = json.RawMessage(def)
		out = append(out, f)
	}
	return out, rows.Err()
}

func planValues(ctx context.Context, tx db.Tx, plan string) (map[string]json.RawMessage, error) {
	rows, done, err := query(ctx, tx, `SELECT feature_key, value FROM plan_entitlements WHERE plan_key = $1`, plan)
	if err != nil {
		return nil, err
	}
	defer done()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = json.RawMessage(v)
	}
	return out, rows.Err()
}

func overrides(ctx context.Context, tx db.Tx, ws uuid.UUID) ([]Override, error) {
	rows, done, err := query(ctx, tx, `SELECT feature_key, value, expires_at FROM workspace_entitlement_overrides WHERE workspace_id = $1 ORDER BY feature_key`, ws)
	if err != nil {
		return nil, err
	}
	defer done()
	var out []Override
	for rows.Next() {
		var o Override
		var v []byte
		if err := rows.Scan(&o.Key, &v, &o.ExpiresAt); err != nil {
			return nil, err
		}
		o.Value = json.RawMessage(v)
		out = append(out, o)
	}
	return out, rows.Err()
}

// query sends one statement through a batch (the sanctioned sink); done closes rows and batch.
func query(ctx context.Context, tx db.Tx, sql string, args ...any) (pgx.Rows, func(), error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := tx.SendBatch(ctx, b)
	rows, err := br.Query()
	if err != nil {
		_ = br.Close()
		return nil, nil, err
	}
	return rows, func() { rows.Close(); _ = br.Close() }, nil
}
