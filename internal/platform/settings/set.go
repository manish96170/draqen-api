package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type stored struct {
	id      uuid.UUID
	value   json.RawMessage
	version int
	locked  bool
}

const (
	selectRowSQL = `SELECT id, value, version, is_locked FROM settings WHERE workspace_id = $1 AND scope_type = $2 AND scope_id = $3 AND key = $4 FOR UPDATE`
	insertRowSQL = `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value, is_locked, locked_by_id, updated_by_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
 ON CONFLICT (workspace_id, scope_type, scope_id, key) DO NOTHING RETURNING id, version`
	updateRowSQL = `UPDATE settings SET value = $3, version = version + 1, updated_by_id = $4 WHERE workspace_id = $1 AND id = $2 RETURNING version`
	deleteRowSQL = `DELETE FROM settings WHERE workspace_id = $1 AND id = $2`
)

// current reads and locks the row of a (scope, key); nil when there is none.
func current(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, s Source) (*stored, error) {
	var r stored
	err := queryRow(ctx, tx, selectRowSQL, ws, s.Scope, s.ID, key).Scan(&r.id, &r.value, &r.version, &r.locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// prepare is the shared start of every write: transaction, key, scope, plan gate.
func (e *Engine) prepare(ctx context.Context, ws uuid.UUID, key Key, s Source) (*Def, error) {
	if _, err := txInfo(ctx, ws); err != nil {
		return nil, err
	}
	def, ok := e.reg.Def(key)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKey, key)
	}
	if err := e.checkScope(def, ws, s); err != nil {
		return nil, err
	}
	if def.FeatureKey != "" {
		if e.ent == nil {
			return nil, fmt.Errorf("%w: key %q needs an entitlements service", ErrNotConfigured, key)
		}
		if err := e.ent.Check(ctx, ws, def.FeatureKey); err != nil {
			return nil, err
		}
	}
	return def, nil
}

// Set writes one override: key, scope, plan, value (type class, schema, instance_max), lock chain, then the row with version+1, the epoch bump and
// setting.updated with old and new. Whoever calls Set has checked the atom of the key (except user scope).
func (e *Engine) Set(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, s Source, value json.RawMessage, by uuid.UUID) error {
	def, err := e.prepare(ctx, ws, key, s)
	if err != nil {
		return err
	}
	if err := e.validateValue(def, value); err != nil {
		return err
	}
	if err := e.checkUnlockedAbove(ctx, tx, ws, def, s); err != nil {
		return err
	}
	var old json.RawMessage
	var id uuid.UUID
	var ver int
	for attempt := 0; ; attempt++ {
		cur, err := current(ctx, tx, ws, key, s)
		if err != nil {
			return err
		}
		if cur != nil {
			if bytes.Equal(canon(cur.value), canon(value)) {
				return nil
			}
			id, old = cur.id, cur.value
			err = queryRow(ctx, tx, updateRowSQL, ws, id, value, by).Scan(&ver)
		} else {
			err = queryRow(ctx, tx, insertRowSQL, ws, s.Scope, s.ID, key, value, false, nil, by).Scan(&id, &ver)
		}
		if err == nil {
			break
		}
		if !errors.Is(err, pgx.ErrNoRows) || attempt >= 3 {
			return mapWrite(err, s.Scope)
		}
	}
	if err := e.track(ctx, tx, ws, id, ver, true); err != nil {
		return err
	}
	if err := e.emitUpdated(ctx, tx, ws, def, s, id, ver, old, value); err != nil {
		return err
	}
	return e.changed(ctx, tx, ws)
}

// Reset removes the override (new = null). A locked row is refused (unlock first); a missing row is a no-op.
func (e *Engine) Reset(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, s Source, by uuid.UUID) error {
	def, err := e.prepare(ctx, ws, key, s)
	if err != nil {
		return err
	}
	cur, err := current(ctx, tx, ws, key, s)
	if err != nil || cur == nil {
		return err
	}
	if cur.locked {
		return lockedErr(s)
	}
	if err := e.checkUnlockedAbove(ctx, tx, ws, def, s); err != nil {
		return err
	}
	if _, err := execSQL(ctx, tx, deleteRowSQL, ws, cur.id); err != nil {
		return err
	}
	if err := e.track(ctx, tx, ws, cur.id, cur.version+1, false); err != nil {
		return err
	}
	if err := e.emitUpdated(ctx, tx, ws, def, s, cur.id, cur.version+1, cur.value, nil); err != nil {
		return err
	}
	return e.changed(ctx, tx, ws)
}

// canon is the comparable form of a JSON value: numbers keep their text, object keys are sorted. Two different numbers are never equal; the same
// number written differently (1.0 and 1) may differ, which costs one extra write and never loses one.
func canon(raw json.RawMessage) []byte {
	v, err := decodeExact(raw)
	if err != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return b
}
