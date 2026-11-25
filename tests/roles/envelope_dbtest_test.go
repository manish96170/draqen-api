//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// ops.system_outbox_envelope returns the envelope of an instance (NULL-workspace) event only; a tenant event of the same id, a wrong timestamp and
// every other role get nothing, whatever the context GUC says.
func TestSystemOutboxEnvelopeIsInstanceOnly(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, sys := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_system", "draqen")
	var id string
	var at time.Time
	if err := su.QueryRow(ctx, fmt.Sprintf(lagAlertInsert+` RETURNING id::text, created_at`, "NULL", "system.outbox_lag_alert", "env")).Scan(&id, &at); err != nil {
		t.Fatal(err)
	}
	var tenantID string
	var tenantAt time.Time
	if err := su.QueryRow(ctx, `SELECT id::text, created_at FROM outbox WHERE workspace_id = $1 LIMIT 1`, wsB).Scan(&tenantID, &tenantAt); err != nil {
		t.Fatal(err)
	}
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		var env *string
		if err := sys.QueryRow(ctx, `SELECT ops.system_outbox_envelope($1::uuid, $2)`, id, at).Scan(&env); err != nil || env == nil || !strings.Contains(*env, "lag_s") {
			t.Errorf("GUC %s: instance envelope: %v %v", g.name, env, err)
		}
		if err := sys.QueryRow(ctx, `SELECT ops.system_outbox_envelope($1::uuid, $2)`, tenantID, tenantAt).Scan(&env); err != nil || env != nil {
			t.Errorf("GUC %s: a tenant envelope came back: %v %v", g.name, env, err)
		}
		if err := sys.QueryRow(ctx, `SELECT ops.system_outbox_envelope($1::uuid, now())`, id).Scan(&env); err != nil || env != nil {
			t.Errorf("GUC %s: wrong timestamp answered: %v %v", g.name, env, err)
		}
	}
	for _, u := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, u, "draqen").Exec(ctx, `SELECT ops.system_outbox_envelope($1::uuid, $2)`, id, at); sqlState(err) != "42501" {
			t.Errorf("%s executes ops.system_outbox_envelope: %v", u, err)
		}
	}
}
