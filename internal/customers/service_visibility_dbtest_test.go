//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

var cVis = cell(customers.AtomVisibilityManage)

var visPeople = map[string][]authz.Cell{"admin": {cRead, cEdit, cNew, cVis}, "viewer": {cRead}, "custmem": {cRead, cVis}}

func visRig(t *testing.T, tag string, cache customers.ScopeCache) *rig {
	return newRigOpts(t, tag, visPeople, func(o *customers.Options) {
		o.Scopes = cache
		o.Enqueue = nil
	})
}

func (r *rig) visState(t *testing.T, id uuid.UUID) (ver, fver int) {
	t.Helper()
	return r.ownerInt(t, `SELECT version FROM customers WHERE id = $1`, id), r.ownerInt(t, `SELECT visibility_filter_version FROM customers WHERE id = $1`, id)
}

func (r *rig) sideRows(t *testing.T) int {
	return r.ownerInt(t, `SELECT (SELECT count(*) FROM outbox WHERE workspace_id = $1 AND envelope->>'type' = 'customer.visibility_changed')
 + (SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = 'customer.visibility_changed')
 + (SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.visibility_recompute')`, r.ws)
}

func TestVisibilitySaveBumpsAndNoOp(t *testing.T) {
	r := visRig(t, "vis1", &customers.MemScopeCache{})
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	own := "own"
	v, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)})
	if err != nil || v.Customer.Version() != 2 {
		t.Fatalf("%v %d", err, v.Customer.Version())
	}
	if ver, fv := r.visState(t, c.ID()); ver != 2 || fv != 0 {
		t.Fatalf("mode change: version %d filter_version %d", ver, fv)
	}
	if n := r.sideRows(t); n != 3 {
		t.Fatalf("outbox+audit+job rows = %d, want 3", n)
	}
	if _, err = r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Mode: customers.Some(&own)}); err != nil {
		t.Fatal(err)
	}
	if n := r.sideRows(t); n != 3 {
		t.Fatalf("a no-op patch wrote %d rows", n-3)
	}
}

func TestVisibilityFilterNeedsCompilerAndLabelMustExist(t *testing.T) {
	r := visRig(t, "vis2", nil)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	doc := json.RawMessage(`{"schema_version":1,"filter":{"priority":{"eq":1}}}`)
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Filter: customers.Some(doc)}); err == nil {
		t.Fatal("a filter was saved without a compiler")
	}
	lab := uuid.New()
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), HideLabelID: customers.Some(&lab)}); code(err) != customers.CodeLabelNotFound {
		t.Fatalf("missing label: %v", err)
	}
	if n := r.sideRows(t); n != 0 {
		t.Fatalf("a refused save left %d rows", n)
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
