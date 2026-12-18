package cycles_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// fakeSettings answers Resolve from a map; a key that is not in it is ErrUnknownKey as in the real registry.
type fakeSettings struct {
	settings.Service
	vals        map[settings.Key]string
	fromDefault map[settings.Key]bool
}

func (f fakeSettings) Resolve(_ context.Context, _ db.Querier, _ uuid.UUID, k settings.Key, _ settings.Context) (settings.Resolved, error) {
	v, ok := f.vals[k]
	if !ok {
		return settings.Resolved{}, settings.ErrUnknownKey
	}
	src := settings.Source{Scope: settings.ScopeTeam}
	if f.fromDefault[k] {
		src = settings.Source{Scope: settings.ScopeDefault}
	}
	return settings.Resolved{Key: k, Value: json.RawMessage(v), Source: src}, nil
}

func TestSettingsPolicyReadsTheThreeKeys(t *testing.T) {
	p := cycles.SettingsPolicy{Settings: fakeSettings{vals: map[settings.Key]string{
		cycles.KeyEnabled: `true`, cycles.KeyCooldownDays: `3`, cycles.KeyTimezone: `"Europe/Berlin"`}}}
	got, err := p.Team(context.Background(), nil, wsID, teamA)
	if err != nil || !got.Enabled || got.CooldownDays != 3 || got.Location.String() != "Europe/Berlin" {
		t.Fatalf("policy %+v %v", got, err)
	}
}

func TestMissingRegistryRowsAreAPolicyProblemNotAnUnknownKeyError(t *testing.T) {
	full := map[settings.Key]string{cycles.KeyEnabled: `true`, cycles.KeyCooldownDays: `0`, cycles.KeyTimezone: `"UTC"`}
	for _, missing := range []settings.Key{cycles.KeyEnabled, cycles.KeyCooldownDays, cycles.KeyTimezone} {
		vals := map[settings.Key]string{}
		for k, v := range full {
			if k != missing {
				vals[k] = v
			}
		}
		_, err := cycles.SettingsPolicy{Settings: fakeSettings{vals: vals}}.Team(context.Background(), nil, wsID, teamA)
		if !errors.Is(err, cycles.ErrPolicyUnavailable) {
			t.Errorf("missing %s: %v", missing, err)
		}
	}
	full[cycles.KeyTimezone] = `"Not/AZone"`
	if _, err := (cycles.SettingsPolicy{Settings: fakeSettings{vals: full}}).Team(context.Background(), nil, wsID, teamA); !errors.Is(err, cycles.ErrPolicyUnavailable) {
		t.Errorf("bad zone: %v", err)
	}
}

func TestCreateWithoutPolicyAnswers503Problem(t *testing.T) {
	s := newServer(t)
	s.e.pol.err = cycles.ErrPolicyUnavailable
	body := `{"team_id":"` + teamA.String() + `","starts_at":"2026-03-01T00:00:00Z","ends_at":"2026-03-15T00:00:00Z"}`
	r := s.Do(t, s.me, "POST", "/v1/cycles", body)
	if r.Status != http.StatusServiceUnavailable || !contains(r.Body, "cycles_policy_unavailable") {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
}

func TestWrongTypedSettingIsAPolicyProblem(t *testing.T) {
	vals := map[settings.Key]string{cycles.KeyEnabled: `"yes"`, cycles.KeyCooldownDays: `0`, cycles.KeyTimezone: `"UTC"`}
	_, err := cycles.SettingsPolicy{Settings: fakeSettings{vals: vals}}.Team(context.Background(), nil, wsID, teamA)
	if !errors.Is(err, cycles.ErrPolicyUnavailable) || !errors.Is(err, settings.ErrTypeMismatch) {
		t.Fatalf("wrong type: %v", err)
	}
}

type regional string

func (r regional) WorkspaceTimezone(context.Context, db.Querier, uuid.UUID) (string, error) {
	return string(r), nil
}

// regional.timezone is registered at team scope only with the default UTC: a team without its own value takes the workspace zone, a team with one keeps it.
func TestTimezoneFallsBackToTheWorkspaceZoneOnlyFromTheDefault(t *testing.T) {
	vals := map[settings.Key]string{cycles.KeyEnabled: `true`, cycles.KeyCooldownDays: `1`, cycles.KeyTimezone: `"UTC"`}
	def := cycles.SettingsPolicy{Settings: fakeSettings{vals: vals, fromDefault: map[settings.Key]bool{cycles.KeyTimezone: true}}, Regional: regional("Asia/Kolkata")}
	if got, err := def.Team(context.Background(), nil, wsID, teamA); err != nil || got.Location.String() != "Asia/Kolkata" {
		t.Fatalf("default source: %+v %v", got, err)
	}
	own := cycles.SettingsPolicy{Settings: fakeSettings{vals: vals}, Regional: regional("Asia/Kolkata")}
	if got, err := own.Team(context.Background(), nil, wsID, teamA); err != nil || got.Location.String() != "UTC" {
		t.Fatalf("team value: %+v %v", got, err)
	}
	bad := cycles.SettingsPolicy{Settings: fakeSettings{vals: vals, fromDefault: map[settings.Key]bool{cycles.KeyTimezone: true}}, Regional: regional("Nope/Zone")}
	if _, err := bad.Team(context.Background(), nil, wsID, teamA); !errors.Is(err, cycles.ErrPolicyUnavailable) {
		t.Fatalf("bad workspace zone: %v", err)
	}
}
