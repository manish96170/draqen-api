package runtimeschema

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// customer.counters_reconcile arrives by a forward migration (the seed file is immutable) and mirrors customer.demand_reconcile in every column but key and description.
func TestCountersReconcileKindSeeded(t *testing.T) {
	d := testkit.NewDB(t)
	if n := count(t, d, `SELECT count(*) FROM job_kinds a, job_kinds b
 WHERE a.key = 'customer.counters_reconcile' AND b.key = 'customer.demand_reconcile'
   AND (a.queue, a.owner_domain, a.cadence, a.run_mode, a.max_attempts, a.timeout_s, a.supports_dry_run, a.enabled) IS NOT DISTINCT FROM (b.queue, b.owner_domain, b.cadence, b.run_mode, b.max_attempts, b.timeout_s, b.supports_dry_run, b.enabled)
   AND a.schedule_class IS NULL AND a.event_kind IS NULL`); n != 1 {
		t.Fatal("customer.counters_reconcile does not mirror customer.demand_reconcile")
	}
}
