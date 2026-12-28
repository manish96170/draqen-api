package views

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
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

// Store is the persistence boundary. It must enforce workspace_id in every query and lock a row before changing it.
type Store interface {
	Create(context.Context, reqctx.Actor, View, Version) (View, error)
	Get(context.Context, reqctx.Actor, uuid.UUID, bool) (View, error)
	Visible(context.Context, reqctx.Actor, PageRequest) ([]View, error)
	Update(context.Context, reqctx.Actor, View, *Version) (View, error)
	Delete(context.Context, reqctx.Actor, uuid.UUID) error
	Restore(context.Context, reqctx.Actor, uuid.UUID) (View, error)
	Versions(context.Context, reqctx.Actor, uuid.UUID, PageRequest) ([]Version, error)
	Version(context.Context, reqctx.Actor, uuid.UUID, int) (Version, error)
	Count(context.Context, reqctx.Actor, Scope) (int, error)
	Seed(context.Context, reqctx.Actor, []View) error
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
