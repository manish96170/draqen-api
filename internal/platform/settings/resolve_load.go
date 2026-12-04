package settings

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The statements end with a sentinel row (NULL columns) that carries the isolation level of the transaction: a map is shared only when it was read
// by a read committed statement, so a repeatable-read snapshot older than a committed write can never publish its stale rows.
const (
	loadSQL = `SELECT scope_type, scope_id, key, value, is_locked, current_setting('transaction_isolation') FROM settings WHERE workspace_id = $1 AND scope_type <> 'user'
 UNION ALL SELECT NULL, NULL, NULL, NULL, NULL, current_setting('transaction_isolation')`
	loadUserSQL = `SELECT scope_type, scope_id, key, value, is_locked, current_setting('transaction_isolation') FROM settings WHERE workspace_id = $1 AND scope_type = 'user' AND scope_id = $2
 UNION ALL SELECT NULL, NULL, NULL, NULL, NULL, current_setting('transaction_isolation')`
	readCommitted = "read committed"
)

// scanRows adds the rows to into and reports whether the statement ran at read committed.
func scanRows(ctx context.Context, q db.Querier, into map[Key][]row, sql string, args ...any) (bool, error) {
	rows, done, err := queryRows(ctx, q, sql, args...)
	if err != nil {
		return false, err
	}
	defer done()
	iso := ""
	for rows.Next() {
		var scope, key *string
		var id *uuid.UUID
		var val json.RawMessage
		var locked *bool
		if err := rows.Scan(&scope, &id, &key, &val, &locked, &iso); err != nil {
			return false, err
		}
		if scope != nil && id != nil && key != nil && locked != nil {
			k := Key(*key)
			into[k] = append(into[k], row{scope: *scope, id: *id, value: val, locked: *locked})
		}
	}
	return iso == readCommitted, rows.Err()
}

// loadMap returns the workspace map: from the cache for a read-only transaction, fresh (never stored) for one that can write, whose own
// uncommitted changes must be visible to it and must never reach another request.
func (e *Engine) loadMap(ctx context.Context, q db.Querier, ws uuid.UUID, ti db.TxInfo) (*wsMap, error) {
	if !ti.Cacheable() {
		return e.fetch(ctx, q, ws)
	}
	ep, err := e.epoch(ctx, ws)
	if err != nil {
		return nil, err
	}
	start := e.clk.Now()
	if m, ok := e.cache.get(ws, ep, start); ok {
		return m, nil
	}
	fence := e.cache.fenceNow()
	m, began, joined, err := e.cache.load(ctx, flightKey{ws, ep, fence}, start, func() (*wsMap, error) { return e.fetch(ctx, q, ws) })
	if err != nil {
		return nil, err
	}
	if joined && !m.shareable { // the leader read an older snapshot: its rows are for its own transaction only
		return e.fetch(ctx, q, ws)
	}
	// the entry ends one TTL after the moment this load began, not after it finished; a load that outlived its TTL is not published
	if until := began.Add(e.ttl); m.shareable && e.clk.Now().Before(until) {
		e.cache.put(ws, m, ep, until, fence)
	}
	return m, nil
}

func (e *Engine) fetch(ctx context.Context, q db.Querier, ws uuid.UUID) (*wsMap, error) {
	m := &wsMap{rows: map[Key][]row{}, users: map[uuid.UUID]map[Key][]row{}}
	rc, err := scanRows(ctx, q, m.rows, loadSQL, ws)
	if err != nil {
		return nil, err
	}
	m.shareable = rc
	return m, nil
}

func (e *Engine) userRows(ctx context.Context, q db.Querier, ws, user uuid.UUID, m *wsMap, store bool) (map[Key][]row, error) {
	m.mu.Lock()
	u, ok := m.users[user]
	m.mu.Unlock()
	if ok {
		return u, nil
	}
	u = map[Key][]row{}
	rc, err := scanRows(ctx, q, u, loadUserSQL, ws, user)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if store && rc && len(m.users) < maxUsers {
		m.users[user] = u
	}
	m.mu.Unlock()
	return u, nil
}
