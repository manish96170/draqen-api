//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// U85-R1-03: CREATE OR REPLACE keeps the ACL of migration 520, so a repeated REVOKE that does nothing could not be seen on a clean upgrade. Here
// the function is deliberately opened to PUBLIC (and to a second role) before 650 runs: 650 must take PUBLIC away and leave EXECUTE to draqen_app.
func TestMigration650ClosesAFunctionOpenedToPublic(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20260101000650_"))
	e.migrateUp(t)
	ctx, su := context.Background(), e.conn(t, "postgres", "draqen")
	const sig = "ops.claim_consumer_inbox(text, uuid)"
	if _, err := su.Exec(ctx, "GRANT EXECUTE ON FUNCTION "+sig+" TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	var open bool
	if err := su.QueryRow(ctx, "SELECT has_function_privilege('draqen_system', '"+sig+"', 'EXECUTE')").Scan(&open); err != nil || !open {
		t.Fatalf("the setup did not open the function to PUBLIC: %v %v", open, err)
	}
	e.mig = nil
	if got := e.migrateUp(t); got != 1 {
		t.Fatalf("650 applied %d migrations, want 1", got)
	}
	for role, want := range map[string]bool{"draqen_app": true, "draqen_system": false, "draqen_worker": false, "draqen_public": false} {
		var got bool
		if err := su.QueryRow(ctx, "SELECT has_function_privilege($1, '"+sig+"', 'EXECUTE')", role).Scan(&got); err != nil || got != want {
			t.Errorf("%s EXECUTE = %v after 650, want %v (%v)", role, got, want, err)
		}
	}
}
