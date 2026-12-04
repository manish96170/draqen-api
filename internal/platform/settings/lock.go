package settings

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	lockedAboveSQL = `SELECT scope_type, scope_id FROM settings WHERE workspace_id = $1 AND key = $2 AND is_locked
 AND (scope_type = 'workspace' AND scope_id = $1 OR scope_type = 'team' AND scope_id = ANY($3)) ORDER BY scope_type DESC, scope_id FOR SHARE`
	setLockSQL = `UPDATE settings SET is_locked = $3, locked_by_id = $4, version = version + 1, updated_by_id = $5 WHERE workspace_id = $1 AND id = $2 RETURNING version`
	ignoredSQL = `SELECT count(*) FROM settings WHERE workspace_id = $1 AND key = $2 AND id <> $3 AND
 CASE scope_type WHEN 'workspace' THEN 0 WHEN 'role' THEN 1 WHEN 'team' THEN 2 WHEN 'project' THEN 2 ELSE 3 END >
 CASE $4::text WHEN 'workspace' THEN 0 WHEN 'role' THEN 1 WHEN 'team' THEN 2 WHEN 'project' THEN 2 ELSE 3 END`
)

func lockedErr(at Source) error { return &Error{Code: CodeLocked, Status: 409, LockedAt: &at} }

// checkUnlockedAbove refuses a write below a lock (409 setting_locked, extensions.locked_at). Upper scopes are the workspace and, for a team, its
// ancestors; the locking rows are read FOR SHARE so a concurrent unlock or lock of that row waits for this transaction. Role locks are not
// considered: which roles apply depends on the user, which a write does not know.
func (e *Engine) checkUnlockedAbove(ctx context.Context, tx db.Tx, ws uuid.UUID, def *Def, s Source) error {
	if !def.Lockable || s.Scope == ScopeWorkspace {
		return nil
	}
	teams := []uuid.UUID{}
	if s.Scope == ScopeTeam && e.teams != nil {
		anc, err := e.teams(ctx, tx, ws, s.ID)
		if err != nil {
			return err
		}
		teams = anc
	}
	var at Source
	err := queryRow(ctx, tx, lockedAboveSQL, ws, def.Key, teams).Scan(&at.Scope, &at.ID)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return lockedErr(at)
}

// Lock sets or clears the lock of a row (setting.locked / setting.unlocked). The key must be lockable; locking a scope that has no row stores the
// default value there first; asking for the state the row already has changes nothing and emits nothing. The caller checks workspace.settings.lock.
func (e *Engine) Lock(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, s Source, locked bool, by uuid.UUID) error {
	def, err := e.prepare(ctx, ws, key, s)
	if err != nil {
		return err
	}
	if !def.Lockable {
		return fieldErr("key", "not_lockable", "This setting cannot be locked.")
	}
	if err := e.checkUnlockedAbove(ctx, tx, ws, def, s); err != nil {
		return err
	}
	cur, err := current(ctx, tx, ws, key, s)
	if err != nil {
		return err
	}
	var id uuid.UUID
	var ver int
	var by2 any
	if locked {
		by2 = by
	}
	switch {
	case cur != nil && cur.locked == locked, cur == nil && !locked:
		return nil
	case cur == nil:
		err = queryRow(ctx, tx, insertRowSQL, ws, s.Scope, s.ID, key, json.RawMessage(def.Default), true, by2, by).Scan(&id, &ver)
		if err == pgx.ErrNoRows {
			return e.Lock(ctx, tx, ws, key, s, locked, by)
		}
	default:
		id = cur.id
		err = queryRow(ctx, tx, setLockSQL, ws, id, locked, by2, by).Scan(&ver)
	}
	if err != nil {
		return mapWrite(err, s.Scope)
	}
	var n int
	if err := queryRow(ctx, tx, ignoredSQL, ws, key, id, s.Scope).Scan(&n); err != nil {
		return err
	}
	if err := e.track(ctx, tx, ws, id, ver, true); err != nil {
		return err
	}
	if err := e.emitLock(ctx, tx, ws, def, s, id, ver, locked, n); err != nil {
		return err
	}
	return e.changed(ctx, tx, ws)
}
