package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// InheritKey is the team setting of 01 4.2 step 7 (bool, default true).
const InheritKey settings.Key = "team.inherit.access"

// InheritFunc reports team.inherit.access of the team.
type InheritFunc func(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error)

// SettingsInherit is the InheritFunc over the settings service.
func SettingsInherit(s settings.Service) InheritFunc {
	return func(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error) {
		return settings.Get[bool](ctx, s, q, ws, InheritKey, settings.Context{TeamID: team})
	}
}
