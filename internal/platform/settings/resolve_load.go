package settings

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const loadSQL = `SELECT scope_type, scope_id, key, value, is_locked FROM settings WHERE workspace_id = $1 AND scope_type <> 'user'`
const loadUserSQL = `SELECT scope_type, scope_id, key, value, is_locked FROM settings WHERE workspace_id = $1 AND scope_type = 'user' AND scope_id = $2`

func scanRows(ctx context.Context, q db.Querier, into map[Key][]row, sql string, args ...any) error {
	rows, done, err := queryRows(ctx, q, sql, args...)
	if err != nil {
		return err
	}
	defer done()
	for rows.Next() {
		var r row
		var k Key
		if err := rows.Scan(&r.scope, &r.id, &k, &r.value, &r.locked); err != nil {
			return err
		}
		into[k] = append(into[k], r)
	}
	return rows.Err()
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
	m, began, err := e.cache.load(ctx, flightKey{ws, ep, fence}, start, func() (*wsMap, error) { return e.fetch(ctx, q, ws) })
	if err != nil {
		return nil, err
	}
	// the entry ends one TTL after the moment this load began, not after it finished; a load that outlived its TTL is not published
	if until := began.Add(e.ttl); e.clk.Now().Before(until) {
		e.cache.put(ws, m, ep, until, fence)
	}
	return m, nil
}

func (e *Engine) fetch(ctx context.Context, q db.Querier, ws uuid.UUID) (*wsMap, error) {
	m := &wsMap{rows: map[Key][]row{}, users: map[uuid.UUID]map[Key][]row{}}
	if err := scanRows(ctx, q, m.rows, loadSQL, ws); err != nil {
		return nil, err
	}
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
	if err := scanRows(ctx, q, u, loadUserSQL, ws, user); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if store && len(m.users) < maxUsers {
		m.users[user] = u
	}
	m.mu.Unlock()
	return u, nil
}
