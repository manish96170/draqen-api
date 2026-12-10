package testkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func reqctxMemberType(s string) reqctx.MemberType { return reqctx.MemberType(s) }

// PlatformSeed is the platform dataset of one (profile, seed): three workspaces with overlapping names, the system roles of each, the
// archetype actors of each (testing-strategy section 4) and bulk members of the first workspace. Pure data: no table is written here.
type PlatformSeed struct {
	Profile    string          `json:"profile"`
	Seed       int64           `json:"seed"`
	Workspaces []SeedWorkspace `json:"workspaces"`
	Roles      []SeedRole      `json:"roles"`
	Members    []SeedMember    `json:"members"`
}

type SeedWorkspace struct {
	ID     uuid.UUID `json:"id"`
	Slug   string    `json:"slug"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type SeedRole struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	SystemKey   string    `json:"system_key"`
	Name        string    `json:"name"`
	MemberType  string    `json:"member_type"`
}

// SeedMember is a user and its membership. WorkspaceID is the zero UUID for the instance admin. Scopes is never nil.
type SeedMember struct {
	UserID        uuid.UUID  `json:"user_id"`
	WorkspaceID   uuid.UUID  `json:"workspace_id"`
	Archetype     string     `json:"archetype"`
	Email         string     `json:"email"`
	RoleKey       string     `json:"role_key"`
	MemberType    string     `json:"member_type"`
	Status        string     `json:"status"`
	Credential    string     `json:"credential"`
	Scopes        []string   `json:"scopes"`
	InstanceAdmin bool       `json:"instance_admin"`
	ExpiresAt     *time.Time `json:"expires_at"`
}

// DumpJSON is the canonical dump: struct field order, no map, ids and times in their text form. Same (profile, seed) gives the same bytes.
func (s PlatformSeed) DumpJSON() ([]byte, error) { return json.Marshal(s) }

// SHA256 is the hex sha256 of DumpJSON.
func (s PlatformSeed) SHA256() (string, error) {
	b, err := s.DumpJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// PlatformApply writes a generated dataset. Which tables take it is up to the module that owns them (identity); the testkit ships none.
type PlatformApply func(ctx context.Context, q db.Querier, s PlatformSeed) error

// PlatformSeedHook is the default generator "platform". A nil apply generates and checks the dataset and writes nothing.
func PlatformSeedHook(fx PlatformFixtures, apply PlatformApply) SeedHook {
	return SeedHook{Name: "platform", Run: func(ctx context.Context, q db.Querier, env SeedEnv) error {
		s, err := GeneratePlatformSeed(fx, env)
		if err != nil {
			return err
		}
		if apply == nil {
			return nil
		}
		if err := apply(ctx, q, s); err != nil {
			return fmt.Errorf("apply: %w", err)
		}
		return nil
	}}
}

// DefaultSeedRegistry is a registry holding the default hooks (today: "platform"); modules Register their own next to them.
func DefaultSeedRegistry(fx PlatformFixtures, apply PlatformApply) *SeedRegistry {
	r := NewSeedRegistry()
	r.Register(PlatformSeedHook(fx, apply))
	return r
}
