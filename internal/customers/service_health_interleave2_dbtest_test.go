//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P1-3: the row is archived (committed) after the page was read and before the lock statement: the locked state decides, so it is cleared, not scored.
func TestHealthArchivedBetweenPageAndLockIsClearedNotScored(t *testing.T) {
	r, c := healthRig(t, "hbl")
	r.scored(t, c, 90, "good")
	r.put(t, "admin", cfgIn(true))
	done := false
	j := customers.HealthJob{AfterPage: func() {
		if !done {
			done = true
			r.owner(t, `UPDATE customers SET status = 'archived' WHERE id = '`+c.String()+`'`)
		}
	}}
	if err := r.runWith(t, j, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("scored an archived customer: %s", got)
	}
}

// P1-3 second case: an archive transaction holds the row lock while the batch runs: skipped, retried, typed error; once committed the row is cleared.
func TestHealthArchiveHoldingTheLockIsSkippedAndRetried(t *testing.T) {
	r, c := healthRig(t, "hal")
	r.scored(t, c, 90, "good")
	r.put(t, "admin", cfgIn(true))
	tx, err := r.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	if _, err = tx.Exec(bg, `UPDATE customers SET status = 'archived' WHERE id = $1`, c); err != nil {
		t.Fatal(err)
	}
	if err = r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); !isErr(err, customers.ErrHealthRetryLater) {
		t.Fatalf("got %v", err)
	}
	if err = tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err = r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("%s", got)
	}
}

// P2: a customer physically deleted between the page and the lock is gone, not "locked": no retry error.
func TestHealthPurgedBetweenPageAndLockIsNotRetried(t *testing.T) {
	r, _ := healthRig(t, "hpg")
	gone := r.insertRaw(t, "Gone", "")
	r.put(t, "admin", cfgIn(true))
	done := false
	j := customers.HealthJob{AfterPage: func() {
		if !done {
			done = true
			r.owner(t, `DELETE FROM customers WHERE id = '`+gone.String()+`'`)
		}
	}}
	if err := r.runWith(t, j, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatalf("a purged row was retried as locked: %v", err)
	}
}

// restore before the lock is scored.
func TestHealthRestoredBeforeTheLockIsScored(t *testing.T) {
	r, _ := healthRig(t, "hrs")
	a := r.insertRaw(t, "Back", "status='archived'")
	r.put(t, "admin", cfgIn(true))
	done := false
	j := customers.HealthJob{AfterPage: func() {
		if !done {
			done = true
			r.owner(t, `UPDATE customers SET status = 'active' WHERE id = '`+a.String()+`'`)
		}
	}}
	if err := r.runWith(t, j, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, a); !strings.HasPrefix(got, "100/good") {
		t.Fatalf("%s", got)
	}
}

// P3: Report counts the customers actually written (scored and cleared), committed batches only.
func TestHealthReportCountsRowsActuallyWritten(t *testing.T) {
	r, _ := healthRig(t, "hrw")
	arch := r.insertRaw(t, "ArchHealth", "status='archived'")
	r.scored(t, arch, 50, "watch")
	r.insertRaw(t, "ArchPlain", "status='archived'") // nothing to clear: not written
	r.put(t, "admin", cfgIn(true))
	var w int
	if err := r.runWith(t, customers.HealthJob{Report: func(a, _ int) { w = a }}, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if w != 2 { // the one active customer scored + the archived one cleared
		t.Fatalf("written %d, want 2", w)
	}
}

// P2-2: a batch size above the maximum is clamped to 500.
func TestHealthBatchIsClampedToTheMaximum(t *testing.T) {
	r, _ := healthRig(t, "hclamp")
	r.bulkCustomers(t, 600)
	r.put(t, "admin", cfgIn(true))
	pages := 0
	j := customers.HealthJob{Batch: 100000, AfterPage: func() { pages++ }}
	if err := r.runWith(t, j, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if pages < 2 {
		t.Fatalf("%d page(s) for 601 customers: the batch was not clamped to 500", pages)
	}
}

// P2-3: a stored band with a NULL score crossing to a new band: no event, so the revision must not move.
func TestHealthRevisionMovesOnlyWithTheEvent(t *testing.T) {
	r, c := healthRig(t, "hrevev")
	r.owner(t, `UPDATE customers SET health_band = 'at_risk', health_score = NULL WHERE id = '`+c.String()+`'`)
	r.put(t, "admin", cfgIn(true))
	if err := r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	ev := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer.health_changed'`, r.ws)
	rev := r.ownerInt(t, `SELECT health_revision FROM customers WHERE id = $1`, c)
	if ev != rev {
		t.Fatalf("revision %d but %d events", rev, ev)
	}
}

// P2-1: exactly ONE retry pass while the lock persists.
func TestHealthRetriesExactlyOnePass(t *testing.T) {
	r, c := healthRig(t, "hpass")
	r.put(t, "admin", cfgIn(true))
	r.lockRow(t, c)
	passes := 0
	err := r.runWith(t, customers.HealthJob{BeforeRetry: func(int) { passes++ }}, customers.HealthPayload{Mode: "workspace"})
	if !isErr(err, customers.ErrHealthRetryLater) || passes != 1 {
		t.Fatalf("%d passes, err %v", passes, err)
	}
}
