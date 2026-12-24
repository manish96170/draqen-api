//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func (r *rig) scored(t *testing.T, id uuid.UUID, score int, band string) {
	t.Helper()
	r.owner(t, `UPDATE customers SET health_score = `+itoaT(score)+`, health_band = '`+band+`', health_signals = '{"schema_version":1}', health_computed_at = now() WHERE id = '`+id.String()+`'`)
}

func itoaT(n int) string { b, _ := json.Marshal(n); return string(b) }

func (r *rig) runWith(t *testing.T, j customers.HealthJob, p customers.HealthPayload) error {
	t.Helper()
	b, _ := json.Marshal(p)
	j.DB = r.h
	return j.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: b})
}

func (r *rig) lockRow(t *testing.T, id uuid.UUID) (release func()) {
	t.Helper()
	tx, err := r.ownerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(bg, `SELECT id FROM customers WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(bg) })
	return func() { _ = tx.Rollback(bg) }
}

// P1-1: a mixed page keeps the applied rows AND the skipped id; the rerun scores the skipped one and stages its crossing exactly once.
func TestHealthMixedPageKeepsSkippedIDsAndStagesTheCrossingOnce(t *testing.T) {
	r, c := healthRig(t, "hmix")
	locked := r.insertRaw(t, "Locked", "")
	r.scored(t, locked, 10, "at_risk") // computes to good: a crossing when it is finally scored
	other := r.insertRaw(t, "Other", "")
	r.put(t, "admin", cfgIn(true))
	release := r.lockRow(t, locked)
	if err := r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); !isErr(err, customers.ErrHealthRetryLater) {
		t.Fatalf("got %v", err)
	}
	for _, id := range []uuid.UUID{c, other} {
		if got := r.hstate(t, id); !strings.HasPrefix(got, "100/good") {
			t.Errorf("a scoreable row of the mixed page was lost: %s", got)
		}
	}
	if got := r.hstate(t, locked); !strings.HasPrefix(got, "10/at_risk") {
		t.Fatalf("the locked row changed: %s", got)
	}
	release()
	if err := r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, locked); !strings.HasPrefix(got, "100/good") || !strings.HasSuffix(got, "/r1") {
		t.Fatalf("%s", got)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer.health_changed' AND idempotency_key LIKE '%' || $2 || ':1'`, r.ws, locked.String()); n != 1 {
		t.Fatalf("%d crossing events", n)
	}
}

// P1-2: a locked NON-scoreable customer with a stale score is retried, then cleared, with no revision bump and no event.
func TestHealthLockedUnscoreableRowIsRetriedThenCleared(t *testing.T) {
	r, _ := healthRig(t, "hlu")
	arch := r.insertRaw(t, "Arch", "status='archived'")
	r.scored(t, arch, 50, "watch")
	r.put(t, "admin", cfgIn(true))
	release := r.lockRow(t, arch)
	if err := r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); !isErr(err, customers.ErrHealthRetryLater) {
		t.Fatalf("got %v", err)
	}
	release()
	if err := r.runWith(t, customers.HealthJob{}, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, arch); got != "-/-/false/false/r0" {
		t.Fatalf("%s", got)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer.health_changed'`, r.ws); n != 0 {
		t.Fatalf("%d events", n)
	}
}
