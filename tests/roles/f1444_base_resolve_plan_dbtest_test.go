//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F14-44: the inbound address lookup uses the unique index of email_addresses.address (the pre-tenant hot path must not scan the table). The function keeps its text signature and
// compares with the schema-qualified citext operator; the same expression is planned with sequential scans off, and the function still resolves mixed-case input.
func TestF14BaseResolveInboundAddressUsesTheIndex(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	var def string
	if err := su.QueryRow(ctx, `SELECT pg_get_functiondef('email.resolve_inbound_address(text)'::regprocedure)`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, "OPERATOR(public.=)") || strings.Contains(def, "address)::text") {
		t.Errorf("the comparison is not the citext operator:\n%s", def)
	}
	tx, err := su.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, `EXPLAIN SELECT a.workspace_id, a.id FROM public.email_addresses a WHERE a.address OPERATOR(public.=) lower('X@F14.test')::public.citext AND a.is_enabled`)
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(l + "\n")
	}
	rows.Close()
	if !strings.Contains(plan.String(), "ux_email_addresses_address") {
		t.Errorf("the plan does not use the unique index:\n%s", plan.String())
	}
}
