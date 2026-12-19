package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// ModeKey is the setting of RULE-8 (workspace and team scope, default free).
const ModeKey settings.Key = "workflow.transition_mode"

// SettingsMode is the ModeSource over the settings service. Any value other than "free" is read as strict (the stricter reading).
type SettingsMode struct{ Settings settings.Service }

var _ ModeSource = SettingsMode{}

func (m SettingsMode) TransitionMode(ctx context.Context, q db.Querier, ws, team uuid.UUID) (string, error) {
	v, err := settings.Get[string](ctx, m.Settings, q, ws, ModeKey, settings.Context{TeamID: team})
	if err != nil {
		return "", err
	}
	if v == ModeFree {
		return ModeFree, nil
	}
	return ModeStrict, nil
}
