//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func f14Pairs(t *testing.T, c *pgx.Conn, q string, args ...any) [][2]uuid.UUID {
	t.Helper()
	rows, err := c.Query(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	var out [][2]uuid.UUID
	for rows.Next() {
		var a, b uuid.UUID
		if err := rows.Scan(&a, &b); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		out = append(out, [2]uuid.UUID{a, b})
	}
	return out
}

// F14-44: the five SECURITY DEFINER functions (draqen_system only): ids and nothing else, leases, argument checks.
func TestF14BaseDefinerFunctions(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	sys := e.conn(t, "draqen_system", "draqen")
	pairs := func(q string, args ...any) [][2]uuid.UUID { return f14Pairs(t, sys, q, args...) }
	// both workspaces hold one due timer and one due survey: the claim spans tenants, returns (workspace, id) and leases them
	for _, c := range []struct{ fn, tag string }{{"sla.claim_due_sla(10)", "isla"}, {"desk.claim_due_csat(10)", "cs1"}} {
		got := pairs(`SELECT * FROM ` + c.fn)
		want := map[[2]uuid.UUID]bool{{wsA, idOf(wsA, c.tag)}: true, {wsB, idOf(wsB, c.tag)}: true}
		if len(got) != 2 || !want[got[0]] || !want[got[1]] {
			t.Errorf("%s returned %v", c.fn, got)
		}
		if again := pairs(`SELECT * FROM ` + c.fn); len(again) != 0 {
			t.Errorf("%s: the lease did not hold, %d rows claimed again", c.fn, len(again))
		}
	}
}

// F14-44: the resolvers return ids only and every function refuses every role but draqen_system.
func TestF14BaseResolversAndCallers(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	pairs := func(q string, args ...any) [][2]uuid.UUID { return f14Pairs(t, sys, q, args...) }
	su := e.conn(t, "postgres", "draqen")
	var hash []byte
	if err := su.QueryRow(ctx, `SELECT token_hash FROM csat_surveys WHERE id = $1`, idOf(wsA, "cs1")).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if got := pairs(`SELECT * FROM desk.resolve_csat_token($1)`, hash); len(got) != 1 || got[0] != [2]uuid.UUID{wsA, idOf(wsA, "cs1")} {
		t.Errorf("resolve_csat_token: %v", got)
	}
	if got := pairs(`SELECT * FROM desk.resolve_csat_token($1)`, []byte("short")); len(got) != 0 {
		t.Errorf("an unknown token resolved: %v", got)
	}
	var w, a, s uuid.UUID
	if err := sys.QueryRow(ctx, `SELECT * FROM email.resolve_inbound_address('SUPPORT-'  || substr(md5($1::text), 1, 10) || '@F14.test')`, wsA).Scan(&w, &a, &s); err != nil || w != wsA || a != idOf(wsA, "ea") || s != idOf(wsA, "src") {
		t.Errorf("resolve_inbound_address: %v %v %v (%v)", w, a, s, err)
	}
	if got := pairs(`SELECT r_workspace, r_address FROM email.resolve_inbound_address('nobody@f14.test')`); len(got) != 0 {
		t.Errorf("an unknown address resolved: %v", got)
	}
	if got := pairs(`SELECT * FROM email.resolve_email_provider_message('ses', 'pm-' || $1::text)`, wsB); len(got) != 1 || got[0] != [2]uuid.UUID{wsB, idOf(wsB, "em1")} {
		t.Errorf("resolve_email_provider_message: %v", got)
	}
	_, err := sys.Exec(ctx, `SELECT * FROM sla.claim_due_sla(0)`)
	expectRefused(t, "claim limit", err, "22023")
	_, err = sys.Exec(ctx, `SELECT * FROM desk.claim_due_csat(1001)`)
	expectRefused(t, "claim limit", err, "22023")
	for _, fn := range []string{"sla.claim_due_sla(1)", "desk.claim_due_csat(1)", "desk.resolve_csat_token('\\x00'::bytea)", "email.resolve_inbound_address('a@b.c')", "email.resolve_email_provider_message('ses', 'x')"} {
		for _, role := range []string{"draqen_app", "draqen_worker", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_authn"} {
			c := e.conn(t, role, "draqen")
			_, err := c.Exec(ctx, `SELECT * FROM `+fn)
			expectRefused(t, role+" calls "+fn, err, "42501")
		}
	}
}
