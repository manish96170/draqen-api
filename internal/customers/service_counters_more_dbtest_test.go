//go:build dbtest

package customers_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestLastActivityIsMonotonic(t *testing.T) {
	r, c := counterRig(t, "cact")
	at := func(s string) { // set through the helper in a tenant transaction
		err := r.h.WithTx(bg, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
			ts, _ := time.Parse("2006-01-02", s)
			_, err := customers.BumpLastActivity(ctx, tx, r.ws, c, ts)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	get := func() string {
		return r.ownerStr(t, `SELECT coalesce(to_char(last_activity_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), 'null') FROM customers WHERE id = $1`, c)
	}
	if get() != "null" {
		t.Fatal(get())
	}
	at("2026-03-01")
	at("2026-02-01")
	if get() != "2026-03-01" {
		t.Fatalf("an older value lowered it: %s", get())
	}
	at("2026-04-01")
	if get() != "2026-04-01" {
		t.Fatal(get())
	}
	if !strings.Contains(r.counterSnap(t), ":v1") {
		t.Fatal("version moved")
	}
}

func TestCounterStatementUsesTheCustomerCategoryIndex(t *testing.T) {
	r, c := counterRig(t, "cidx")
	r.addIssue(t, 1, q(c), "started", "", "")
	r.owner(t, `ANALYZE issues`)
	plan := customers.ExplainCounter(t, r.h, r.ws, c)
	if !strings.Contains(plan, "ix_issues_cust_cat") {
		t.Fatalf("plan does not use ix_issues_cust_cat:\n%s", plan)
	}
}

// foreignOpen reads open_issue_count of a customer of another workspace as the schema owner with THAT workspace set.
func (r *rig) foreignOpen(t *testing.T, ws, c uuid.UUID) (s string) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, `SELECT open_issue_count::text FROM customers WHERE id = $1`, c).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRefreshUnderRowSecurityIgnoresAnotherWorkspace(t *testing.T) {
	r, c := counterRig(t, "crls")
	ws2, _, c2 := r.second(t, "crls2", "Foreign")
	r.addIssue(t, 1, q(c), "started", "", "")
	if res, err := customers.RefreshCustomer(bg, r.h, r.ws, c2); err != nil || res != customers.RefreshMissing {
		t.Fatalf("a customer of another workspace is invisible: %v %v", res, err)
	}
	r.refresh(t, c)
	if r.pair(t, c) != "1/0" || r.foreignOpen(t, ws2, c2) != "0" {
		t.Fatal("cross-workspace write")
	}
}

// P1 (review round 1): the counters are computed as the app role, so the restrictive policy issues.security_level_guard hides restricted issues from the
// job: the cached counters UNDERCOUNT them. No sanctioned bypass exists for this module (no TxOptions option, no definer function; GUCs and SET ROLE are
// forbidden), so this test pins the fail-safe behaviour: lane A must provide an elevated read for the counters.
func TestCountersUndercountRestrictedIssuesAsTheAppRole(t *testing.T) {
	r, c := counterRig(t, "csec")
	r.addIssue(t, 1, q(c), "started", "", "")
	r.addIssue(t, 2, q(c), "started", "", "breached")
	r.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+r.user("admin").String()+`');
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id = md5(':WS:ci2')::uuid; ALTER TABLE issues ENABLE TRIGGER issues_security_guard`)
	r.refresh(t, c)
	if got := r.pair(t, c); got != "1/0" {
		t.Fatalf("the job role sees only unrestricted issues: got %s, want 1/0 (true value 2/1)", got)
	}
	if r.ownerInt(t, `SELECT count(*) FROM issues WHERE customer_id = $1 AND deleted_at IS NULL`, c) != 2 {
		t.Fatal("fixture")
	}
}
