//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// F00-U110: grant matrix rows of the three retention tables.
func init() {
	matrix = append(matrix,
		want{"draqen_app", "retention_targets", "SELECT", "default_days", true}, want{"draqen_app", "retention_targets", "INSERT", "", false},
		want{"draqen_app", "retention_targets", "UPDATE", "default_days", false}, want{"draqen_app", "retention_targets", "DELETE", "", false},
		want{"draqen_system", "retention_targets", "SELECT", "key", true}, want{"draqen_system", "retention_targets", "INSERT", "", false},
		want{"draqen_system", "retention_targets", "UPDATE", "default_days", false}, want{"draqen_system", "retention_targets", "DELETE", "", false},
		want{"draqen_app", "retention_policies", "SELECT", "retention_days", true}, want{"draqen_app", "retention_policies", "INSERT", "", true},
		want{"draqen_app", "retention_policies", "UPDATE", "retention_days", true}, want{"draqen_app", "retention_policies", "UPDATE", "target", false},
		want{"draqen_app", "retention_policies", "UPDATE", "workspace_id", false}, want{"draqen_app", "retention_policies", "UPDATE", "team_id", false},
		want{"draqen_app", "retention_policies", "DELETE", "", true},
		want{"draqen_system", "retention_policies", "SELECT", "retention_days", true}, want{"draqen_system", "retention_policies", "INSERT", "", false}, want{"draqen_system", "retention_policies", "SELECT", "last_estimate", false}, want{"draqen_system", "retention_policies", "SELECT", "updated_by_id", false},
		want{"draqen_system", "retention_policies", "UPDATE", "retention_days", false}, want{"draqen_system", "retention_policies", "DELETE", "", false},
		want{"draqen_app", "purge_runs", "SELECT", "error", true}, want{"draqen_app", "purge_runs", "INSERT", "", false},
		want{"draqen_app", "purge_runs", "UPDATE", "status", false}, want{"draqen_app", "purge_runs", "DELETE", "", false},
		want{"draqen_system", "purge_runs", "SELECT", "error", true}, want{"draqen_system", "purge_runs", "SELECT", "requested_by_id", false}, want{"draqen_system", "purge_runs", "INSERT", "", true},
		want{"draqen_system", "purge_runs", "UPDATE", "status", true}, want{"draqen_system", "purge_runs", "UPDATE", "target", false},
		want{"draqen_system", "purge_runs", "UPDATE", "workspace_id", false}, want{"draqen_system", "purge_runs", "DELETE", "", false},
	)
	for _, r := range []string{"draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		for _, tb := range []string{"retention_targets", "retention_policies", "purge_runs"} {
			matrix = append(matrix, want{r, tb, "SELECT", "", false})
		}
	}
}

// The registry cannot be written by any runtime role, even through a statement the matrix does not list.
func TestRetentionTargetsReadOnlyForRuntimeRoles(t *testing.T) {
	e := setup(t)
	for _, role := range []string{"draqen_app", "draqen_system"} {
		tx, done := inRole(e, t, role, "")
		for _, q := range []string{`INSERT INTO retention_targets (key, owner_domain, min_days, max_days, is_workspace_configurable, mechanism) VALUES ('x', '06', 0, 0, true, 'batch_delete')`,
			`UPDATE retention_targets SET is_workspace_configurable = true`, `DELETE FROM retention_targets`} {
			if _, st := try(tx, q); st != "42501" {
				t.Errorf("%s %q: %s", role, q, st)
			}
		}
		var n int
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM retention_targets`).Scan(&n); err != nil || n != len(retentionOracle) {
			t.Errorf("%s reads %d rows: %v", role, n, err)
		}
		done()
	}
}
