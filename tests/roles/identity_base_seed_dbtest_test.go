//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// seedUser is the one user and wsA and wsB are the two workspaces that exist on every database of the suite: since F02-48 the platform tables that name a user or a
// workspace (vouchers, retention_policies, config_epochs and the like) have the foreign keys the platform migrations promised.
const seedUser = "00000000-0000-0000-0000-0000000000f0"

func (e *env) seedIdentityParents(t testing.TB) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	for _, q := range []string{
		`INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('` + seedUser + `', 'human', 'seed@example.test', 'Seed', now())`,
		`INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('` + wsA.String() + `', 'seed-a', 'Seed A', '{}'), ('` + wsB.String() + `', 'seed-b', 'Seed B', '{}')`,
	} {
		if _, err := su.Exec(context.Background(), q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

// seedTeam creates a team with the given id (the key is derived from the id, so two teams never collide).
func (e *env) seedTeam(t testing.TB, ws, id uuid.UUID) {
	t.Helper()
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ($1::uuid, $2, 'T' || upper(substr(md5($1::uuid::text), 1, 6)), 'seed', 'a')`, id, ws); err != nil {
		t.Fatalf("seed team: %v", err)
	}
}
