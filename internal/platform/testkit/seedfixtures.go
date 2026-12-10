package testkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// PlatformFixtures is testdata/platform: the role list, the actor archetypes and the golden snapshot hashes (testing-strategy section 4).
// Unapproved export (the row names the three files, not a Go shape).
type PlatformFixtures struct {
	Roles     []RoleFixture
	Actors    ActorFixtures
	Snapshots SnapshotFixtures
}

type RoleFixture struct {
	SystemKey  string `json:"system_key"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	MemberType string `json:"member_type"`
}

type ActorFixtures struct {
	Workspaces []struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"workspaces"`
	Archetypes []Archetype `json:"archetypes"`
	Instance   struct {
		Name string `json:"name"`
	} `json:"instance_admin"`
	Bulk struct {
		Roles []string `json:"roles"`
	} `json:"bulk"`
}

// Archetype is one named actor every workspace of every profile contains.
type Archetype struct {
	Name       string   `json:"name"`
	Role       string   `json:"role"`
	Status     string   `json:"status"`
	Credential string   `json:"credential"`
	Scopes     []string `json:"scopes"`
	Expired    bool     `json:"expired"`
}

// SnapshotFixtures holds, per profile, the extra bulk members of the first workspace and the sha256 of the dump for GoldenSeed.
type SnapshotFixtures struct {
	GoldenSeed int64                      `json:"golden_seed"`
	Profiles   map[string]ProfileSnapshot `json:"profiles"`
}

type ProfileSnapshot struct {
	ExtraMembers int    `json:"extra_members"`
	SHA256       string `json:"sha256"`
}

// LoadPlatformFixtures reads testdata/platform of this checkout (found from db/migrations, see migrationsRoot) and refuses a role,
// archetype or profile that does not fit together, so a bad edit fails here and not inside a generator.
func LoadPlatformFixtures() (PlatformFixtures, error) {
	mig, err := migrationsRoot()
	if err != nil {
		return PlatformFixtures{}, err
	}
	return loadPlatformFixtures(filepath.Join(filepath.Dir(filepath.Dir(mig)), "testdata", "platform"))
}

func loadPlatformFixtures(dir string) (PlatformFixtures, error) {
	var fx PlatformFixtures
	var roles struct {
		Roles []RoleFixture `json:"roles"`
	}
	for name, into := range map[string]any{"roles.json": &roles, "actors.json": &fx.Actors, "snapshots.json": &fx.Snapshots} {
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: fixed file names under the module testdata directory
		if err != nil {
			return fx, fmt.Errorf("testkit: fixtures: %w", err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			return fx, fmt.Errorf("testkit: fixtures: %s: %w", name, err)
		}
	}
	fx.Roles = roles.Roles
	return fx, fx.validate()
}

func (fx PlatformFixtures) validate() error {
	keys := map[string]bool{}
	for _, r := range fx.Roles {
		if r.SystemKey == "" || keys[r.SystemKey] || !memberTypes[reqctxMemberType(r.MemberType)] {
			return fmt.Errorf("testkit: fixtures: bad or duplicate role %q", r.SystemKey)
		}
		keys[r.SystemKey] = true
	}
	roles := slices.Clone(fx.Actors.Bulk.Roles)
	for _, a := range fx.Actors.Archetypes {
		roles = append(roles, a.Role)
	}
	for _, r := range roles {
		if !keys[r] {
			return fmt.Errorf("testkit: fixtures: actor role %q is not in roles.json", r)
		}
	}
	if len(fx.Actors.Workspaces) == 0 || len(fx.Actors.Bulk.Roles) == 0 {
		return errors.New("testkit: fixtures: actors.json needs workspaces and bulk roles")
	}
	for _, p := range SeedProfiles {
		if _, ok := fx.Snapshots.Profiles[p]; !ok {
			return fmt.Errorf("testkit: fixtures: snapshots.json lacks profile %q", p)
		}
	}
	return nil
}
