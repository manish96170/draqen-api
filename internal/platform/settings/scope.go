package settings

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Error codes of a refused write. apperr cannot be imported here (apperr imports authz, which imports this package), so the typed error carries
// the code and status of the matching apperr code and the router renders it (owner question: a hook in apperr.Wrap).
const (
	CodeValidation = "validation_failed"
	CodeLocked     = "setting_locked"
)

type FieldError struct{ Path, Code, Message string }

type Error struct {
	Code     string
	Status   int
	Fields   []FieldError
	LockedAt *Source // setting_locked: extensions.locked_at
	Cause    error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return "settings: " + e.Code + ": " + e.Cause.Error()
	}
	return "settings: " + e.Code
}

func (e *Error) Unwrap() error { return e.Cause }

// ErrScopeDeferred is the error of a scope whose target table does not exist yet (U96: team, project, role and user rows are refused by
// settings_guard with SQLSTATE 0A000). It is returned, never swallowed, so a caller can never believe the value was stored.
var ErrScopeDeferred = errors.New("settings: scope has no validated target table yet")

// scopeSupported is the write gate. Only workspace is served until the owners of the team, role, project and member tables replace settings_guard
// with the 03 3.30 validation (U96 follow-up); this must change in the same PR as that migration, never before.
func scopeSupported(scope string) bool { return scope == ScopeWorkspace }

func deferredScope(scope string) error {
	pg := &pgconn.PgError{Code: "0A000", Message: "scope " + scope + " has no validated target table yet"}
	e := fieldErr("scope", "scope_unavailable", "This scope cannot hold settings yet.")
	e.Cause = fmt.Errorf("%w: %s: %w", ErrScopeDeferred, scope, pg)
	return e
}

// mapWrite turns the database refusal of a deferred scope into the same typed error as the Go gate, so the trigger stays a second wall.
func mapWrite(err error, scope string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "0A000" {
		return deferredScope(scope)
	}
	return err
}

func fieldErr(path, code, msg string) *Error {
	return &Error{Code: CodeValidation, Status: 422, Fields: []FieldError{{Path: path, Code: code, Message: msg}}}
}

// checkScope: the key allows the scope (RULE-18), the scope is served, and a workspace scope names the workspace itself.
func (e *Engine) checkScope(def *Def, ws uuid.UUID, s Source) error {
	if !in(s.Scope, def.Scopes) {
		return fieldErr("scope", "scope_not_allowed", "This setting does not allow that scope.")
	}
	if !e.scopeOK(s.Scope) {
		return deferredScope(s.Scope)
	}
	if s.ID == uuid.Nil || s.Scope == ScopeWorkspace && s.ID != ws {
		return fieldErr("scope.id", "scope_target", "The scope target is not valid.")
	}
	return nil
}

const deleteScopeSQL = `DELETE FROM settings WHERE workspace_id = $1 AND scope_type = $2 AND scope_id = $3`

// DeleteScope is the hook of the owners of teams, roles and members (03 3.30): it removes every override of the scope target, bumps the epoch and
// drops the cache when anything was removed. It emits no event: the rows go with their owner. The workspace scope is never deleted here.
func (e *Engine) DeleteScope(ctx context.Context, tx db.Tx, ws uuid.UUID, scopeType string, scopeID uuid.UUID) error {
	if _, err := txInfo(ctx, ws); err != nil {
		return err
	}
	if !in(scopeType, allScopes) || scopeType == ScopeWorkspace || scopeID == uuid.Nil {
		return fieldErr("scope", "scope_target", "The scope target is not valid.")
	}
	tag, err := execSQL(ctx, tx, deleteScopeSQL, ws, scopeType, scopeID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return e.changed(ctx, tx, ws)
}

// changed bumps the epoch in the writing transaction and drops this process's map once the transaction has committed.
func (e *Engine) changed(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	if err := e.epochs.Bump(ctx, tx, ws); err != nil {
		return err
	}
	tx.OnCommit(func(context.Context) { e.cache.invalidate(ws) })
	return nil
}

// ListScope resolves every key that allows the scope for the context of that scope target (hot path GET /v1/teams/{id}/settings).
func (e *Engine) ListScope(ctx context.Context, q db.Querier, ws uuid.UUID, s Source) ([]Resolved, error) {
	c := Context{}
	switch s.Scope {
	case ScopeWorkspace:
	case ScopeTeam:
		c.TeamID = s.ID
	case ScopeRole:
		c.RoleIDs = []uuid.UUID{s.ID}
	case ScopeUser:
		c.UserID = s.ID
	default:
		return nil, deferredScope(s.Scope)
	}
	var out []Resolved
	for _, d := range e.reg.All() {
		if !in(s.Scope, d.Scopes) {
			continue
		}
		r, err := e.Resolve(ctx, q, ws, d.Key, c)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
