//go:build dbtest

package customers_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestHealthConfigConflictBodyIsGatedLikeGet(t *testing.T) {
	r, _ := healthRig(t, "hconf")
	r.put(t, "admin", cfgIn(false))
	stale := 7
	in := cfgIn(false)
	in.ExpectedVersion = &stale
	for _, who := range []string{"admin", "manager"} {
		_, err := r.svc.PutHealthConfig(r.ctx, r.actor(who), in)
		var ae *apperr.Error
		if !asAppErr(err, &ae) || ae.Code != apperr.CodeConflict {
			t.Fatalf("%s: %v", who, err)
		}
		_, has := ae.Extensions["current"]
		if has != (who == "admin") {
			t.Errorf("%s: current present = %v", who, has)
		}
	}
}

// P1-2: every successful PUT body is gated by the GET read decision: a manager without customer.read gets only is_enabled and version.
func TestHealthConfigPutBodiesAreGatedLikeGet(t *testing.T) {
	r, _ := healthRig(t, "hgate")
	only := func(what string, v any, want int) {
		t.Helper()
		m := keys(t, v)
		_, a := m["is_enabled"]
		_, b := m["version"]
		if len(m) != want || !a || !b {
			t.Errorf("%s: keys %v", what, m)
		}
	}
	only("saved, manager", r.put(t, "manager", cfgIn(false)), 2)
	only("no-op, manager", r.put(t, "manager", cfgIn(false)), 2)
	in := cfgIn(false)
	in.WindowDays = 30
	only("saved again, manager", r.put(t, "manager", in), 2)
	only("no-op, admin", r.put(t, "admin", in), 7)
	in.WindowDays = 31
	only("saved, admin", r.put(t, "admin", in), 7)
}

func TestHealthJobIdempotentScoresOnlyActiveLiveAndStampsNull(t *testing.T) {
	r, c := healthRig(t, "hidem")
	arch := r.insertRaw(t, "Arch", "status='archived'")
	gone := r.insertRaw(t, "Gone", "deleted_at=now()")
	merged := r.insertRaw(t, "Merged", "merged_into_customer_id='"+c.String()+"'")
	r.put(t, "admin", cfgIn(true))
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	first := r.hstate(t, c)
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	if r.hstate(t, c) != first || !strings.HasPrefix(first, "100/good") {
		t.Fatalf("%s then %s", first, r.hstate(t, c))
	}
	for name, id := range map[string]uuid.UUID{"archived": arch, "deleted": gone, "merged": merged} {
		if got := r.hstate(t, id); got != "-/-/false/false/r0" {
			t.Errorf("%s scored: %s", name, got)
		}
	}
	if v := r.ownerInt(t, `SELECT version FROM customers WHERE id = $1`, c); v != 1 {
		t.Errorf("the job bumped the version to %d", v)
	}
}
func TestHealthStaleConfigVersionWritesNothing(t *testing.T) {
	r, c := healthRig(t, "hstale")
	r.put(t, "admin", cfgIn(true))
	in := cfgIn(true)
	in.WindowDays = 30
	r.put(t, "admin", in) // version 2
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("an obsolete job wrote %s", got)
	}
	r.put(t, "admin", cfgIn(false))
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace"}); err != nil { // health disabled meanwhile
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("a job of a disabled workspace wrote %s", got)
	}
}

func TestHealthLockedRowIsTypedRetryLaterAndRetriedOnce(t *testing.T) {
	r, c := healthRig(t, "hlock")
	r.put(t, "admin", cfgIn(true))
	cn := r.ownerConn(t)
	tx, err := cn.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	if _, err = tx.Exec(bg, `SELECT id FROM customers WHERE id = $1 FOR UPDATE`, c); err != nil {
		t.Fatal(err)
	}
	if err = r.runHealth(t, customers.HealthPayload{Mode: "workspace"}); !isErr(err, customers.ErrHealthRetryLater) {
		t.Fatalf("got %v", err)
	}
	released := false
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	err = customers.HealthJob{DB: r.h, BeforeRetry: func(pass int) {
		if pass == 0 && !released {
			released = true
			_ = tx.Rollback(bg)
		}
	}}.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: b})
	if err != nil || !strings.HasPrefix(r.hstate(t, c), "100/good") {
		t.Fatalf("%v %s", err, r.hstate(t, c))
	}
}

// P3: the report counts only committed batches.
func TestHealthReportExcludesRolledBackBatches(t *testing.T) {
	r, _ := healthRig(t, "hrep")
	r.put(t, "admin", cfgIn(true))
	var w, x int
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	err := customers.HealthJob{DB: r.h, Report: func(a, c int) { w, x = a, c }, AfterApply: func() error { return errors.New("injected") }}.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: b})
	if err == nil || w != 0 || x != 0 {
		t.Fatalf("err %v reported %d/%d for a rolled-back batch", err, w, x)
	}
}
