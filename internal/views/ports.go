package views

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type Scope string

const (
	ScopePersonal  Scope = "personal"
	ScopeTeam      Scope = "team"
	ScopeWorkspace Scope = "workspace"
)

type View struct {
	ID, WorkspaceID, OwnerID, TeamID uuid.UUID
	Entity                           filter.Entity
	Scope                            Scope
	Name, SortKey                    string
	Filter                           filter.AST
	Display                          map[string]any
	Version, LastVersionNo           int
	IsSystem                         bool
	SystemKey                        string
	DeletedAt                        *time.Time
}

type Version struct {
	Number    int
	Name      string
	Filter    filter.AST
	Display   map[string]any
	ChangedBy uuid.UUID
	CreatedAt time.Time
}

type CreateInput struct {
	Entity        filter.Entity
	Scope         Scope
	TeamID        uuid.UUID
	Name, SortKey string
	Filter        filter.AST
	Display       map[string]any
}
type UpdateInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	Name            *string
	Scope           *Scope
	TeamID          *uuid.UUID
	SortKey         *string
	Filter          *filter.AST
	Display         *map[string]any
}
type PageRequest struct{ First int }

// Store is the persistence boundary. Every query includes workspace_id. Create and Restore atomically enforce their respective
// scope limit, and Update performs WHERE workspace_id=$1 AND id=$2 AND version=$3. It also enforces live, case-insensitive
// uniqueness on (owner_id, scope, team_id, name). Each write receives an event
// that it must stage through events.From(tx).Emit in the SAME transaction as
// the data mutation. A false updated result means stale and stages nothing.
type Store interface {
	Create(context.Context, reqctx.Actor, View, Version, int, events.Event) (View, error)
	Get(context.Context, reqctx.Actor, uuid.UUID, bool) (View, error)
	Visible(context.Context, reqctx.Actor, PageRequest) ([]View, error)
	Update(context.Context, reqctx.Actor, View, *Version, int, events.Event) (View, bool, error)
	Delete(context.Context, reqctx.Actor, uuid.UUID, events.Event) error
	Restore(context.Context, reqctx.Actor, uuid.UUID, int, events.Event) (View, error)
	Versions(context.Context, reqctx.Actor, uuid.UUID, PageRequest) ([]Version, error)
	Version(context.Context, reqctx.Actor, uuid.UUID, int) (Version, error)
	Seed(context.Context, reqctx.Actor, []View, []events.Event) error
}

type API interface {
	Create(context.Context, reqctx.Actor, CreateInput) (View, error)
	Get(context.Context, reqctx.Actor, uuid.UUID) (View, error)
	List(context.Context, reqctx.Actor, PageRequest) ([]View, error)
	Update(context.Context, reqctx.Actor, UpdateInput) (View, error)
	Delete(context.Context, reqctx.Actor, uuid.UUID) error
	Restore(context.Context, reqctx.Actor, uuid.UUID) (View, error)
	Versions(context.Context, reqctx.Actor, uuid.UUID, PageRequest) ([]Version, error)
	RestoreVersion(context.Context, reqctx.Actor, uuid.UUID, int, int) (View, error)
	SeedSystem(context.Context, reqctx.Actor, uuid.UUID, []string) error
}
