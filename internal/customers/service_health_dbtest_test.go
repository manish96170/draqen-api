//go:build dbtest

package customers_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

var hp = map[string][]authz.Cell{
	"admin":   {cRead, cEdit, cNew, cell(customers.AtomHealthManage)},
	"viewer":  {cRead},
	"manager": {cell(customers.AtomHealthManage)}, // may save, may not read
	"nogrant": {},
}

func healthRig(t *testing.T, tag string) (*rig, uuid.UUID) {
	t.Helper()
	r := newRig(t, tag, hp)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	seedIssues(t, r, c.ID().String())
	r.owner(t, `UPDATE issues SET customer_id = NULL`)
	return r, c.ID()
}

func cfgIn(enabled bool) customers.HealthConfigInput {
	return customers.HealthConfigInput{IsEnabled: enabled, WindowDays: 90, Bands: customers.HealthBandsInput{HealthyMin: 70, WatchMin: 40},
		Weights: nums("open_escalations", "0.30", "sla_breaches", "0.30", "csat", "0.25", "ticket_volume_trend", "0.15")}
}

func (r *rig) put(t *testing.T, who string, in customers.HealthConfigInput) customers.HealthConfigView {
	t.Helper()
	v, err := r.svc.PutHealthConfig(r.ctx, r.actor(who), in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (r *rig) runHealth(t *testing.T, p customers.HealthPayload) error {
	t.Helper()
	b, _ := json.Marshal(p)
	return customers.HealthJob{DB: r.h}.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: b})
}

func (r *rig) hstate(t *testing.T, id uuid.UUID) string {
	return r.ownerStr(t, `SELECT coalesce(health_score::text,'-') || '/' || coalesce(health_band,'-') || '/' || (health_computed_at IS NOT NULL)::text || '/' || (health_signals IS NOT NULL)::text || '/r' || health_revision FROM customers WHERE id = $1`, id)
}

func (r *rig) breachCust(t *testing.T, n int, cust uuid.UUID, state string) {
	r.addIssue(t, n, q(cust), "started", "", state)
	r.owner(t, fmt.Sprintf(`INSERT INTO issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at, breached_at)
VALUES (md5(':WS:hs%d')::uuid, ':WS:', md5(':WS:ci%d')::uuid, 'resolution', md5(':WS:pol')::uuid, md5(':WS:pv')::uuid, md5(':WS:cal')::uuid, 1, 'calendar', 3600, now(), now())`, n, n))
}

func TestHealthConfigDefaultsAndReadGating(t *testing.T) {
	r, _ := healthRig(t, "hcfg")
	v, err := r.svc.GetHealthConfig(r.ctx, r.actor("viewer"))
	if err != nil || v.IsEnabled || v.Version != 0 || v.WindowDays != 90 || v.RecomputeCron != "0 3 * * *" {
		t.Fatalf("%+v %v", v, err)
	}
	m := keys(t, v)
	for _, k := range []string{"is_enabled", "window_days", "weights", "bands", "signal_params", "recompute_cron", "version"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	if len(m) != 7 {
		t.Errorf("keys %v", m)
	}
	if _, err = r.svc.GetHealthConfig(r.ctx, r.actor("nogrant")); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("nogrant get %v", err)
	}
	if _, err = r.svc.GetHealthConfig(r.ctx, r.actor("custmem")); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("customer get %v", err)
	}
	for _, who := range []string{"viewer", "nogrant"} {
		if _, err = r.svc.PutHealthConfig(r.ctx, r.actor(who), cfgIn(false)); code(err) != string(apperr.CodeForbidden) {
			t.Errorf("%s put %v", who, err)
		}
	}
}

func TestHealthConfigPutEventAuditAndNoop(t *testing.T) {
	r, _ := healthRig(t, "hput")
	v := r.put(t, "admin", cfgIn(false))
	if v.Version != 1 {
		t.Fatalf("version %d", v.Version)
	}
	r.put(t, "admin", cfgIn(false)) // unchanged: nothing
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer_health_config.updated'`, r.ws); n != 1 {
		t.Fatalf("%d events", n)
	}
	in := cfgIn(false)
	in.WindowDays = 30
	if v = r.put(t, "admin", in); v.Version != 2 {
		t.Fatalf("version %d", v.Version)
	}
	evs, _ := r.envelopes(t, "customer_health_config.updated")
	if len(evs) != 2 {
		t.Fatal(len(evs))
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = 'customer_health_config.updated' AND level = 'log'`, r.ws); n != 2 {
		t.Fatalf("%d audit rows", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM change_log WHERE workspace_id = $1 AND entity_type = 'customer_health_config'`, r.ws); n != 2 {
		t.Fatalf("%d change rows", n)
	}
	// disabled to disabled queues nothing
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.health_recompute'`, r.ws); n != 0 {
		t.Fatalf("%d jobs", n)
	}
}

func TestHealthEnableQueuesFullRecomputeAndDisableQueuesClear(t *testing.T) {
	r, c := healthRig(t, "hjobs")
	r.put(t, "admin", cfgIn(true))
	if got := r.ownerStr(t, `SELECT payload->>'mode' || '/' || (payload->>'config_version') || '|' || idempotency_key FROM jobs WHERE workspace_id = $1 AND kind = 'customer.health_recompute'`, r.ws); !strings.HasPrefix(got, "workspace/1|") {
		t.Fatal(got)
	}
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); !strings.HasPrefix(got, "100/good/true/true/r0") {
		t.Fatalf("scored %s", got)
	}
	r.put(t, "admin", cfgIn(false))
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND payload->>'mode' = 'clear' AND (payload->>'config_version')::int = 2`, r.ws); n != 1 {
		t.Fatal("no clear job")
	}
	if err := r.runHealth(t, customers.HealthPayload{Mode: "clear", ConfigVersion: 2}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("not cleared: %s", got)
	}
}
