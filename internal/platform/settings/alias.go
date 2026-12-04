package settings

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// contextOf is the resolution context of a scope target (a team, a role, a user); the workspace has none.
func contextOf(s Source) (Context, error) {
	switch s.Scope {
	case ScopeWorkspace, "":
		return Context{}, nil
	case ScopeTeam:
		return Context{TeamID: s.ID}, nil
	case ScopeRole:
		return Context{RoleIDs: []uuid.UUID{s.ID}}, nil
	case ScopeUser:
		return Context{UserID: s.ID}, nil
	}
	return Context{}, deferredScope(s.Scope)
}

// GetAt is the F04 spelling settings.Get(ctx, ws, scope, key) (F00 2.3): the typed read at one scope target. Get[T] keeps the frozen name.
func GetAt[T any](ctx context.Context, s Service, q db.Querier, ws uuid.UUID, scope Source, key Key) (T, error) {
	var zero T
	c, err := contextOf(scope)
	if err != nil {
		return zero, err
	}
	return Get[T](ctx, s, q, ws, key, c)
}

// Effective is settings.Effective(ctx, ws, key, teamID) (any, source): the value as JSON-decoded data and its source as "default", "workspace"
// or "<scope>:<id>". Unlike the doc spelling it returns the error, because a failed read must never look like an unset value.
func Effective(ctx context.Context, s Service, q db.Querier, ws uuid.UUID, key Key, team uuid.UUID) (any, string, error) {
	r, err := s.Resolve(ctx, q, ws, key, Context{TeamID: team})
	if err != nil {
		return nil, "", err
	}
	var v any
	if err := json.Unmarshal(r.Value, &v); err != nil {
		return nil, "", err
	}
	src := r.Source.Scope
	if src != ScopeDefault && src != ScopeWorkspace {
		src = fmt.Sprintf("%s:%s", src, r.Source.ID)
	}
	return v, src, nil
}
