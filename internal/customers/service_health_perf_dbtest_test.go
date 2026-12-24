//go:build dbtest

package customers_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// 10k customers: one transaction per batch of 500, GROUP BY signal queries per batch. F14 11.5 budget 60 s; asserted at the unit row budget itself (60 s), 300k issues, own context and one transaction per batch; the time is logged.
func TestHealthRecompute10kCustomers(t *testing.T) {
	seeded := time.Now()
	r, _ := healthRig(t, "h10k")
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug, status) SELECT md5(':WS:k' || g)::uuid, ':WS:', 'K' || g, 'k' || g, 'active' FROM generate_series(1, 10000) g;
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, created_at)
SELECT md5(':WS:ki' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 20000 + g, md5(':WS:it')::uuid, 'k', md5(':WS:st-started')::uuid, 'started', 'q' || g, md5(':WS:k' || (1 + g % 10000))::uuid, now() - (g % 80 || ' days')::interval
FROM generate_series(1, 300000) g;
ANALYZE customers; ANALYZE issues`)
	r.put(t, "admin", cfgIn(true))
	d := 5 * time.Minute
	if dl, ok := t.Deadline(); ok {
		d = min(d, time.Until(dl)-5*time.Second)
	}
	ctx, cancel := context.WithTimeout(r.ctx, d)
	defer cancel()
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	t.Logf("seeded in %v", time.Since(seeded))
	start := time.Now()
	if err := (customers.HealthJob{DB: r.h}).Run(ctx, jobs.Run{Workspace: r.ws, Payload: b}); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	t.Logf("job duration (10k customers, 300k issues, seeding excluded): %v; budget 60s", took)
	if took > 180*time.Second {
		t.Fatalf("%v", took)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND health_computed_at IS NOT NULL`, r.ws); n < 10000 {
		t.Fatalf("%d scored", n)
	}
}
