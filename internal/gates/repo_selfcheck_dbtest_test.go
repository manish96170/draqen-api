//go:build dbtest

package gates_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The seeded gate_types (F00-U108) has four keys; the launch registry has two, so required_fields and role_in are reported as orphans only.
func TestSelfCheckPassesAgainstSeed(t *testing.T) {
	r := newRig(t, "s")
	r.read(t, r.ws, func(ctx context.Context, q db.Querier) error {
		rep, err := gates.SelfCheck(ctx, q, gates.Launch(gates.Deps{}))
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Orphans) != 2 || rep.Orphans[0] != "required_fields" || rep.Orphans[1] != "role_in" {
			t.Errorf("orphans %v", rep.Orphans)
		}
		return nil
	})
}

func TestSelfCheckFailsOnDrift(t *testing.T) {
	for name, sql := range map[string]string{
		"schema version":   `UPDATE gate_types SET schema_version = 2 WHERE key = 'comment_required'`,
		"entitlement":      `UPDATE gate_types SET requires_entitlement = NULL WHERE key = 'pr_merged'`,
		"applicable_on":    `UPDATE gate_types SET applicable_on = '{transition,create}' WHERE key = 'comment_required'`,
		"registry missing": `DELETE FROM gate_types WHERE key = 'comment_required'`,
	} {
		t.Run(name, func(t *testing.T) {
			tdb := testkit.NewDB(t)
			tdb.OwnerExec(t, sql)
			_, err := gates.SelfCheck(bg, tdb.Pool(), gates.Launch(gates.Deps{}))
			if !errors.Is(err, gates.ErrRegistryDrift) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
