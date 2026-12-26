//go:build dbtest

package customers_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func TestVisibilityAuditHoldsBeforeAfterAndJobsAreOnePerSave(t *testing.T) {
	cache := &customers.MemScopeCache{}
	r := visRig(t, "vis5", cache)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	cache.Put(r.ws, c.ID(), customers.CustomerScope{Version: 1})
	own, hidden := "own", "hidden"
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Get(r.ws, c.ID(), 1, ""); ok {
		t.Fatal("the cache kept the entry after the save")
	}
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), AssigneeDisplay: customers.Some(&hidden)}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(DISTINCT idempotency_key) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.visibility_recompute'`, r.ws); n != 2 {
		t.Fatalf("%d distinct jobs for 2 saves", n)
	}
	got := r.ownerStr(t, `SELECT p.before::text || '|' || p.after::text FROM audit_payloads p JOIN audit_log l ON l.id = p.id
 WHERE l.workspace_id = $1 AND l.target_id = $2 ORDER BY l.created_at DESC, l.id DESC LIMIT 1`, r.ws, c.ID())
	for _, want := range []string{`"visibility_mode": "own"`, `"assignee_display": null`, `"assignee_display": "hidden"`, `"hide_label_id": null`} {
		if !strings.Contains(got, want) {
			t.Errorf("audit before|after lacks %s: %s", want, got)
		}
	}
}

func TestVisibilityModeSaveNeedsNoCompilerAndConcurrentSaves(t *testing.T) {
	r := visRig(t, "vis6", nil)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	r.owner(t, `UPDATE customers SET visibility_filter = '{"schema_version":1,"filter":{"priority":{"eq":1}}}' WHERE id = '`+c.ID().String()+`'`)
	own, org, one := "own", "org", 1
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); err != nil {
		t.Fatalf("a mode save with an old stored filter and no compiler: %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	// Both concurrent saves change the mode own -> org, so neither is a no-op (a no-op skips the version check and would count as a second winner).
	for i, m := range []*string{&org, &org} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), ExpectedVersion: ptr(2), Mode: customers.Some(m)})
		}()
	}
	wg.Wait()
	_ = one
	ok := 0
	for _, e := range errs {
		if e == nil {
			ok++
		} else if code(e) != "conflict" {
			t.Errorf("loser: %v", e)
		}
	}
	if ok != 1 {
		t.Fatalf("%d winners of 2 saves with one version", ok)
	}
}

func TestVisibilityCrossTenantAndCustomerScopedActor(t *testing.T) {
	mineID := uid("raw/vis7/Mine")
	r := newRigOpts(t, "vis7", map[string][]authz.Cell{"admin": {cRead, cEdit, cNew, cVis}, "lead": {cRead, scoped(customers.AtomVisibilityManage, mineID)}}, nil)
	mine := customers.GetQuery{Ref: r.insertRaw(t, "Mine", "").String()}
	other := customers.GetQuery{Ref: r.insertRaw(t, "Other", "").String()}
	own := "own"
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("lead"), customers.SettingsPatch{Ref: mine.Ref, Mode: customers.Some(&own)}); err != nil {
		t.Fatalf("scoped customer: %v", err)
	}
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("lead"), customers.SettingsPatch{Ref: other.Ref, Mode: customers.Some(&own)}); code(err) != "not_found" {
		t.Fatalf("another customer: %v", err)
	}
	if _, err := r.svc.PreviewSettings(r.ctx, r.actor("lead"), customers.SettingsPatch{Ref: other.Ref, Mode: customers.Some(&own)}); code(err) != "not_found" {
		t.Fatalf("preview of another customer: %v", err)
	}
	ws2, c2 := uuid.New(), uuid.New()
	r.owner(t, `ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('`+ws2.String()+`', 'o-y', 'O', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
SELECT set_config('app.workspace_id', '`+ws2.String()+`', false);
INSERT INTO customers (id, workspace_id, name, slug, status) VALUES ('`+c2.String()+`', '`+ws2.String()+`', 'X', 'x-corp', 'active')`)
	if _, err := r.svc.PreviewSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c2.String(), Mode: customers.Some(&own)}); code(err) != "not_found" {
		t.Fatalf("cross-tenant preview: %v", err)
	}
}

func TestVisibilityVersionConflictAndAuthz(t *testing.T) {
	r := visRig(t, "vis3", nil)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	own, stale := "own", 7
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), ExpectedVersion: &stale, Mode: customers.Some(&own)}); code(err) != "conflict" {
		t.Fatalf("stale version: %v", err)
	}
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("viewer"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); code(err) != "forbidden" {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("custmem"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); code(err) != "forbidden" {
		t.Fatalf("customer-type actor: %v", err)
	}
	if _, err := r.svc.PreviewSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if n := r.sideRows(t); n != 0 {
		t.Fatalf("preview wrote %d rows", n)
	}
}
