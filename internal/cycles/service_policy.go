package cycles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// Setting keys read for a team (data-model 03 3.29 rows 722-729, F11 section 2.2). The keys must be in setting_defs of the deployment: an unknown key
// is an error and never reads as "enabled" or as a zero cooldown.
const (
	KeyEnabled      settings.Key = "cycles.enabled"
	KeyCooldownDays settings.Key = "cycles.cooldown_days"
	KeyTimezone     settings.Key = "regional.timezone"
)

// SettingsPolicy is the Policy over the settings service. The team time zone is regional.timezone resolved for the team, which falls back to the
// workspace value (decision D-F11-9 (a)).
type SettingsPolicy struct{ Settings settings.Service }

var _ Policy = SettingsPolicy{}

// Team reads the three settings. A key that is not in the registry, a value of the wrong type or an unknown time zone is ErrPolicyUnavailable (the
// cause is kept), never "enabled" and never a zero cooldown.
func (p SettingsPolicy) Team(ctx context.Context, q db.Querier, ws, team uuid.UUID) (TeamPolicy, error) {
	c := settings.Context{TeamID: team}
	on, err := settings.Get[bool](ctx, p.Settings, q, ws, KeyEnabled, c)
	if err != nil {
		return TeamPolicy{}, unavailable(err)
	}
	days, err := settings.Get[int](ctx, p.Settings, q, ws, KeyCooldownDays, c)
	if err != nil {
		return TeamPolicy{}, unavailable(err)
	}
	name, err := settings.Get[string](ctx, p.Settings, q, ws, KeyTimezone, c)
	if err != nil {
		return TeamPolicy{}, unavailable(err)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return TeamPolicy{}, unavailable(err)
	}
	return TeamPolicy{Enabled: on, CooldownDays: days, Location: loc}, nil
}

func unavailable(err error) error {
	if errors.Is(err, settings.ErrUnknownKey) || errors.Is(err, settings.ErrTypeMismatch) {
		return fmt.Errorf("%w: %w", ErrPolicyUnavailable, err)
	}
	var pe *time.ParseError
	if errors.As(err, &pe) || strings.Contains(err.Error(), "unknown time zone") {
		return fmt.Errorf("%w: %w", ErrPolicyUnavailable, err)
	}
	return err
}
