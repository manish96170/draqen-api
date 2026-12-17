package cycles

import (
	"context"
	"encoding/json"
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

// RegionalReader reads the workspace time zone (workspace_regional.timezone).
type RegionalReader interface {
	WorkspaceTimezone(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
}

// SettingsPolicy is the Policy over the settings service. regional.timezone is registered at team scope only, with the default UTC; a team without its
// own value (the resolved source is the default) takes the workspace time zone from Regional (decision D-F11-9 (a)). Without Regional the default stands.
type SettingsPolicy struct {
	Settings settings.Service
	Regional RegionalReader
}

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
	name, err := p.timezone(ctx, q, ws, c)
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

func (p SettingsPolicy) timezone(ctx context.Context, q db.Querier, ws uuid.UUID, c settings.Context) (string, error) {
	if r, ok := p.Settings.(interface{ Registry() settings.Registry }); ok {
		if err := settings.CheckType[string](r.Registry(), KeyTimezone); err != nil {
			return "", err
		}
	}
	res, err := p.Settings.Resolve(ctx, q, ws, KeyTimezone, c)
	if err != nil {
		return "", err
	}
	var name string
	if err := json.Unmarshal(res.Value, &name); err != nil {
		return "", fmt.Errorf("%w: %q: %w", settings.ErrTypeMismatch, KeyTimezone, err)
	}
	if res.Source.Scope == settings.ScopeDefault && p.Regional != nil {
		return p.Regional.WorkspaceTimezone(ctx, q, ws)
	}
	return name, nil
}
