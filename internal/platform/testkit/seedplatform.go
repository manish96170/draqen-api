package testkit

import (
	"fmt"
	"time"
)

// GeneratePlatformSeed builds the dataset from the fixtures and the hook environment: ids and bulk choices come only from env.
func GeneratePlatformSeed(fx PlatformFixtures, env SeedEnv) (PlatformSeed, error) {
	prof, ok := fx.Snapshots.Profiles[env.Profile]
	if !ok {
		return PlatformSeed{}, fmt.Errorf("testkit: no fixture for profile %q", env.Profile)
	}
	byKey := map[string]RoleFixture{}
	for _, r := range fx.Roles {
		byKey[r.SystemKey] = r
	}
	s := PlatformSeed{Profile: env.Profile, Seed: env.Seed}
	for _, w := range fx.Actors.Workspaces {
		ws := SeedWorkspace{ID: env.NewID(), Slug: "ws-" + w.Key, Name: w.Name, Status: w.Status}
		s.Workspaces = append(s.Workspaces, ws)
		for _, r := range fx.Roles {
			s.Roles = append(s.Roles, SeedRole{ID: env.NewID(), WorkspaceID: ws.ID, SystemKey: r.SystemKey, Name: r.Name, MemberType: r.MemberType})
		}
		for _, a := range fx.Actors.Archetypes {
			m := newMember(env, ws, a.Name, a.Role, byKey[a.Role].MemberType)
			m.Status, m.Credential, m.Scopes = a.Status, a.Credential, append([]string{}, a.Scopes...)
			if a.Expired {
				exp := env.Clock.Now().Add(-24 * time.Hour)
				m.ExpiresAt = &exp
			}
			s.Members = append(s.Members, m)
		}
	}
	first := s.Workspaces[0]
	for i := range prof.ExtraMembers {
		role := fx.Actors.Bulk.Roles[env.Rand.IntN(len(fx.Actors.Bulk.Roles))]
		m := newMember(env, first, fmt.Sprintf("member-%05d", i), role, byKey[role].MemberType)
		m.Status, m.Credential = "active", "session"
		s.Members = append(s.Members, m)
	}
	id := env.NewID()
	s.Members = append(s.Members, SeedMember{UserID: id, Archetype: fx.Actors.Instance.Name, Email: fx.Actors.Instance.Name + "@instance.example",
		Status: "active", Credential: "session", Scopes: []string{}, InstanceAdmin: true})
	return s, nil
}

func newMember(env SeedEnv, ws SeedWorkspace, name, role, memberType string) SeedMember {
	return SeedMember{UserID: env.NewID(), WorkspaceID: ws.ID, Archetype: name, Email: name + "@" + ws.Slug + ".example",
		RoleKey: role, MemberType: memberType, Scopes: []string{}}
}
