//go:build dbtest

package customers_test

import (
	"encoding/json"
	"errors"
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
	lab := uuid.New()
	r.owner(t, `INSERT INTO labels (id, workspace_id, name) VALUES ('`+lab.String()+`', ':WS:', 'L')`)
	doc := json.RawMessage(`{"schema_version":1,"filter":{"labels":{"eq":"` + lab.String() + `"}}}`)
	if _, err := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Filter: customers.Some(doc)}); !errors.Is(err, customers.ErrNoFilterCompiler) {
		t.Fatalf("a filter without a compiler: %v", err)
	}
	if code(err0(r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), HideLabelID: customers.Some(ptr(uuid.New()))}))) != customers.CodeLabelNotFound {
		t.Fatal("missing hide label accepted")
	}
	if ver, fv := r.visState(t, c.ID()); ver != 1 || fv != 0 || r.sideRows(t) != 0 {
		t.Fatalf("a refused save changed state: version %d filter_version %d rows %d", ver, fv, r.sideRows(t))
	}
	if _, err := r.svc.PreviewSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), HideLabelID: customers.Some(ptr(uuid.New()))}); code(err) != customers.CodeLabelNotFound {
		t.Fatalf("preview with a missing hide label: %v", err)
	}
}

func err0(_ customers.SettingsResult, err error) error { return err }

func TestVisibilityFilterIDsMustBeInTheWorkspace(t *testing.T) {
	r := visRig(t, "vis4", nil)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	other, foreign := uuid.New(), uuid.New()
	r.owner(t, `ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('`+other.String()+`', 'o-x', 'O', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
SELECT set_config('app.workspace_id', '`+other.String()+`', false);
INSERT INTO labels (id, workspace_id, name) VALUES ('`+foreign.String()+`', '`+other.String()+`', 'F')`)
	doc := json.RawMessage(`{"schema_version":1,"filter":{"labels":{"in":["` + foreign.String() + `"]}}}`)
	for _, f := range []func() error{
		func() error {
			_, e := r.svc.SaveSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Filter: customers.Some(doc)})
			return e
		},
		func() error {
			_, e := r.svc.PreviewSettings(r.ctx, r.actor("admin"), customers.SettingsPatch{Ref: c.Slug(), Filter: customers.Some(doc)})
			return e
		},
	} {
		if code(f()) != customers.CodeFilterIDNotFound {
			t.Fatal("a foreign-workspace id was accepted")
		}
	}
}
