//go:build dbtest

package customers_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func (r *rig) bulkCustomers(t *testing.T, n int) {
	t.Helper()
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug, status) SELECT md5(':WS:bulk' || g)::uuid, ':WS:', 'Bulk ' || g, 'bulk-' || g, 'active' FROM generate_series(1, `+strconv.Itoa(n)+`) g`)
}

func (r *rig) holdRow(t *testing.T, id uuid.UUID) pgx.Tx {
	t.Helper()
	tx, err := r.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(bg, `SELECT 1 FROM customers WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestReconcileRepairsInjectedDriftAcrossBatches(t *testing.T) {
	r, c := counterRig(t, "rdrift")
	r.bulkCustomers(t, 1100)
	r.addIssue(t, 1, q(c), "started", "", "breached")
	r.owner(t, `UPDATE customers SET open_issue_count = 7, breached_open_count = 3 WHERE workspace_id = ':WS:' AND name LIKE 'Bulk %'`)
	r.owner(t, `UPDATE customers SET open_issue_count = 9 WHERE id = '`+c.String()+`'`)
	before := r.ownerStr(t, `SELECT string_agg(id::text || version, ',' ORDER BY id) FROM customers WHERE workspace_id = $1`, r.ws)
	var repaired int
	job := customers.ReconcileJob{DB: r.h, Report: func(n int) { repaired = n }}
	if err := job.Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	if repaired != 1101 || r.pair(t, c) != "1/1" {
		t.Fatalf("repaired %d, customer %s", repaired, r.pair(t, c))
	}
	if r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND (open_issue_count, breached_open_count) <> (0, 0) AND id <> $2`, r.ws, c) != 0 {
		t.Fatal("drift left")
	}
	if after := r.ownerStr(t, `SELECT string_agg(id::text || version, ',' ORDER BY id) FROM customers WHERE workspace_id = $1`, r.ws); after != before {
		t.Fatal("version moved")
	}
	if r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type LIKE 'customer.%'`, r.ws) != r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer.created'`, r.ws) {
		t.Fatal("reconcile emitted an event")
	}
	repaired = -1
	if err := job.Run(bg, jobs.Run{Workspace: r.ws}); err != nil || repaired != 0 {
		t.Fatal("second run must change nothing", err, repaired)
	}
}

func TestReconcileLockedRowIsSkippedThenRepairedInTheSecondPass(t *testing.T) {
	r, c := counterRig(t, "rlock")
	r.bulkCustomers(t, 600)
	r.addIssue(t, 1, q(c), "started", "", "")
	r.owner(t, `UPDATE customers SET open_issue_count = 5 WHERE id = '`+c.String()+`'`)
	tx := r.holdRow(t, c)
	released := false
	job := customers.ReconcileJob{DB: r.h, BeforeRetry: func(int) {
		if r.pair(t, c) != "5/0" {
			t.Error("a locked row must be untouched before the retry")
		}
		_ = tx.Rollback(bg)
		released = true
	}}
	if err := job.Run(bg, jobs.Run{Workspace: r.ws}); err != nil || !released || r.pair(t, c) != "1/0" {
		t.Fatal(err, released, r.pair(t, c))
	}
}

func TestReconcileStillLockedReturnsTheTypedError(t *testing.T) {
	r, c := counterRig(t, "rstuck")
	r.owner(t, `UPDATE customers SET open_issue_count = 5 WHERE id = '`+c.String()+`'`)
	tx := r.holdRow(t, c)
	defer func() { _ = tx.Rollback(bg) }()
	passes := 0
	err := customers.ReconcileJob{DB: r.h, BeforeRetry: func(int) { passes++ }}.Run(bg, jobs.Run{Workspace: r.ws})
	if !errors.Is(err, customers.ErrReconcileRetryLater) || passes != 2 || r.pair(t, c) != "5/0" {
		t.Fatal(err, passes)
	}
}

func TestReconcileDoesNotTouchOtherWorkspaces(t *testing.T) {
	r, c := counterRig(t, "rws")
	ws2, _, c2 := r.second(t, "rws2", "Foreign")
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws2.String()+"', false); UPDATE customers SET open_issue_count = 4 WHERE id = '"+c2.String()+"'")
	if err := (customers.ReconcileJob{DB: r.h}).Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	if r.foreignOpen(t, ws2, c2) != "4" || r.pair(t, c) != "0/0" {
		t.Fatal("scope")
	}
}
