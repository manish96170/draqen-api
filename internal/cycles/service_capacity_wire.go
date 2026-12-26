package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// KeyCapacityEnabled is cycles.capacity_enabled (data-model 03 3.29): RULE-17 answers 409 capacity_disabled on a put while it is false.
const KeyCapacityEnabled settings.Key = "cycles.capacity_enabled"

// SettingsCapacity reads KeyCapacityEnabled for a team through the settings service. An unknown key or a value of the wrong type is ErrPolicyUnavailable.
type SettingsCapacity struct{ Settings settings.Service }

var _ CapacitySetting = SettingsCapacity{}

func (p SettingsCapacity) Enabled(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error) {
	if p.Settings == nil {
		return false, ErrPolicyUnavailable
	}
	on, err := settings.Get[bool](ctx, p.Settings, q, ws, KeyCapacityEnabled, settings.Context{TeamID: team})
	if err != nil {
		return false, unavailable(err)
	}
	return on, nil
}

// WithCapacity sets the capacity store and the setting; both are required together, so a half wired module answers 503 (ErrNoCapacity).
func (s *Cycles) WithCapacity(st CapacityStore, set CapacitySetting) *Cycles {
	s.capStore, s.capSet = nil, nil
	if !isNil(st) {
		s.capStore = st
	}
	if !isNil(set) {
		s.capSet = set
	}
	return s
}

func (s *Cycles) capacityWired() bool { return !isNil(s.capStore) && !isNil(s.capSet) }
