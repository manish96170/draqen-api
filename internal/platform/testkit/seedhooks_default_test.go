package testkit

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func loadFx(t *testing.T) PlatformFixtures {
	t.Helper()
	fx, err := LoadPlatformFixtures()
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

func generate(t *testing.T, fx PlatformFixtures, profile string, seed int64) PlatformSeed {
	t.Helper()
	var out PlatformSeed
	r := DefaultSeedRegistry(fx, func(_ context.Context, _ db.Querier, s PlatformSeed) error { out = s; return nil })
	if err := r.Run(context.Background(), nil, profile, seed); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlatformSeedMatchesGoldenSnapshots(t *testing.T) {
	fx := loadFx(t)
	for _, p := range SeedProfiles {
		sum, err := generate(t, fx, p, fx.Snapshots.GoldenSeed).SHA256()
		if err != nil {
			t.Fatal(err)
		}
		if want := fx.Snapshots.Profiles[p].SHA256; sum != want {
			t.Errorf("%s: dump sha256 %s, snapshots.json has %q (update only when the generator change is intended)", p, sum, want)
		}
	}
}

func TestPlatformSeedDeterministicAndSeedSensitive(t *testing.T) {
	fx := loadFx(t)
	a, _ := generate(t, fx, "small", 5).SHA256()
	b, _ := generate(t, fx, "small", 5).SHA256()
	c, _ := generate(t, fx, "small", 6).SHA256()
	if a != b || a == c {
		t.Fatalf("same seed must repeat, another seed must differ: %s %s %s", a, b, c)
	}
}

func TestPlatformSeedShape(t *testing.T) {
	fx := loadFx(t)
	s := generate(t, fx, "small", 1)
	if len(s.Workspaces) != 3 || len(s.Roles) != 3*len(fx.Roles) {
		t.Fatalf("workspaces=%d roles=%d", len(s.Workspaces), len(s.Roles))
	}
	want := 3*len(fx.Actors.Archetypes) + fx.Snapshots.Profiles["small"].ExtraMembers + 1
	if len(s.Members) != want {
		t.Fatalf("members = %d, want %d", len(s.Members), want)
	}
	ids, emails, instance, expired, suspended := map[string]bool{}, map[string]bool{}, 0, 0, 0
	for _, m := range s.Members {
		ids[m.UserID.String()], emails[m.Email] = true, true
		if m.InstanceAdmin {
			instance++
			if m.WorkspaceID.String() != "00000000-0000-0000-0000-000000000000" || m.RoleKey != "" {
				t.Errorf("instance admin must have no workspace or role: %+v", m)
			}
		}
		if m.ExpiresAt != nil && m.ExpiresAt.Before(Epoch) {
			expired++
		}
		if m.Status == "suspended" {
			suspended++
		}
	}
	if len(ids) != len(s.Members) || len(emails) != len(s.Members) || instance != 1 || expired != 3 || suspended != 3 {
		t.Fatalf("ids=%d emails=%d instance=%d expired=%d suspended=%d of %d", len(ids), len(emails), instance, expired, suspended, len(s.Members))
	}
}

func TestPlatformFixturesAgreeWithCatalogAndDBRoles(t *testing.T) {
	fx := loadFx(t)
	root, err := migrationsRoot()
	if err != nil {
		t.Fatal(err)
	}
	cat, err := os.ReadFile(root + "/../../catalogs-snapshot/permissions.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ddl, err := os.ReadFile(root + "/identity/20261210040200_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	var codes string
	for _, l := range strings.Split(string(cat), "\n") {
		if strings.HasPrefix(l, "role_member_type:") {
			codes = strings.TrimPrefix(l, "role_member_type:")
		}
	}
	var types map[string]string
	if err := json.Unmarshal([]byte(codes), &types); err != nil {
		t.Fatal(err)
	}
	if len(types) != len(fx.Roles) {
		t.Fatalf("catalog has %d roles, roles.json %d", len(types), len(fx.Roles))
	}
	for _, r := range fx.Roles {
		if types[r.Code] != r.MemberType || !strings.Contains(string(ddl), "'"+r.SystemKey+"'") {
			t.Errorf("role %s disagrees with the catalog or the roles table check", r.SystemKey)
		}
	}
}

func TestPlatformFixturesRefuseBrokenFiles(t *testing.T) {
	fx := loadFx(t)
	bad := fx
	bad.Actors.Archetypes = append([]Archetype{{Name: "x", Role: "nope"}}, fx.Actors.Archetypes...)
	if err := bad.validate(); err == nil {
		t.Fatal("unknown actor role must be refused")
	}
	bad = fx
	bad.Snapshots.Profiles = map[string]ProfileSnapshot{"tiny": {}}
	if err := bad.validate(); err == nil {
		t.Fatal("missing profile must be refused")
	}
	if _, err := loadPlatformFixtures(t.TempDir()); err == nil {
		t.Fatal("missing files must be refused")
	}
}
