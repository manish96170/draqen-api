//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// config.branding_public (3.24): the effective projection, attribute by attribute: workspace row, else instance row, else null; seven keys and nothing else.
func TestConfigBrandingPublicIsTheEffectiveProjection(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	for _, q := range []string{
		`UPDATE branding SET app_name = 'Instance', accent_color = '#112233', footer_i18n = '{"en":"inst"}', email_templates = '{"v":1}', contrast_report = '{"min_ratio":5}' WHERE workspace_id IS NULL`,
		`UPDATE branding SET app_name = 'Acme', tokens = '{"v":1}', legal_i18n = '{"en":{"text":"x"}}' WHERE workspace_id = '` + wsA.String() + `'`,
	} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const q = `SELECT config.branding_public($1)::text`
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	var got string
	if err := tx.QueryRow(ctx, q, wsA).Scan(&got); err != nil {
		t.Fatal(err)
	}
	done()
	for _, want := range []string{`"app_name": "Acme"`, `"accent_color": "#112233"`, `"tokens": {"v": 1}`, `"footer_i18n": {"en": "inst"}`, `"logo_file_id": null`, `"logo_dark_file_id": null`, `"favicon_file_id": null`} {
		if !strings.Contains(got, want) {
			t.Errorf("projection %s lacks %s", got, want)
		}
	}
	for _, leak := range []string{"email_templates", "contrast_report", "legal_i18n", "logo_url"} {
		if strings.Contains(got, leak) {
			t.Errorf("projection leaks %s: %s", leak, got)
		}
	}
	var keys int
	tx, done = inRole(e, t, "draqen_app", wsB.String())
	defer done()
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM jsonb_object_keys(config.branding_public($1))`, wsB).Scan(&keys); err != nil || keys != 7 {
		t.Errorf("keys of the projection: %d (%v)", keys, err)
	}
	var name string
	if err := tx.QueryRow(ctx, `SELECT config.branding_public($1) ->> 'app_name'`, wsB).Scan(&name); err != nil || name != "Instance" {
		t.Errorf("workspace B inherits the instance name: %q (%v)", name, err)
	}
}

func TestConfigBrandingPublicRefusals(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	for _, c := range []struct{ state, arg, want string }{
		{wsA.String(), wsB.String(), "42501"},
		{"empty", wsA.String(), "42501"},
		{wsA.String(), "00000000-0000-0000-0000-000000000000", "22023"},
		{wsA.String(), "", "22023"},
	} {
		tx, done := inRole(e, t, "draqen_app", c.state)
		var arg any = c.arg
		if c.arg == "" {
			arg = nil
		}
		if _, st := try(tx, `SELECT config.branding_public($1::uuid)`, arg); st != c.want {
			t.Errorf("context %q workspace %q: state %q, want %s", c.state, c.arg, st, c.want)
		}
		done()
	}
}

// config.list_blueprints (3.20): the instance (built-in) rows and the rows of the context workspace, never those of another workspace, instance rows first.
func TestConfigListBlueprints(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	if _, err := su.Exec(ctx, `INSERT INTO blueprints (id, workspace_id, key, name_i18n, source, is_builtin) VALUES
	  (gen_random_uuid(), NULL, 'support', '{"en":"Support"}', 'builtin', true), (gen_random_uuid(), NULL, 'blank', '{"en":"Blank"}', 'builtin', true)`); err != nil {
		t.Fatal(err)
	}
	for ws, want := range map[string]string{wsA.String(): "blank,support,mine", wsB.String(): "blank,support,mine"} {
		tx, done := inRole(e, t, "draqen_app", ws)
		var got string
		var other int
		if err := tx.QueryRow(ctx, `SELECT string_agg(key, ',' ORDER BY ord), count(*) FILTER (WHERE workspace_id IS NOT NULL AND workspace_id <> $1) FROM config.list_blueprints() WITH ORDINALITY AS l(id, workspace_id, key, name_i18n, description_i18n, source, source_url, is_builtin, latest_version, archived_at, created_at, ord)`, ws).Scan(&got, &other); err != nil || got != want || other != 0 {
			t.Errorf("workspace %s: %q other=%d (%v), want %q", ws, got, other, err, want)
		}
		done()
	}
	tx, done := inRole(e, t, "draqen_app", "empty")
	defer done()
	if _, st := try(tx, `SELECT * FROM config.list_blueprints()`); st != "42501" {
		t.Errorf("no context: %q", st)
	}
}

func TestConfigInstanceReadFunctionsShape(t *testing.T) {
	e := setup(t)
	for _, fn := range []string{"config.branding_public(uuid)", "config.list_blueprints()"} {
		if got := column(t, e, `SELECT p.proowner::regrole::text || '|' || p.prosecdef::text || '|' || array_to_string(p.proconfig, ';') FROM pg_proc p WHERE p.oid = $1::regprocedure`, fn); len(got) != 1 || got[0] != "draqen_definer|true|search_path=pg_catalog, pg_temp" {
			t.Errorf("%s: %v", fn, got)
		}
		for r, want := range map[string]string{"draqen_app": "true", "draqen_worker": "false", "draqen_system": "false", "draqen_authn": "false", "draqen_public": "false", "draqen_reporting": "false"} {
			if got := column(t, e, `SELECT has_function_privilege($1, $2::regprocedure, 'EXECUTE')::text`, r, fn); got[0] != want {
				t.Errorf("%s EXECUTE of %s = %s", r, fn, got[0])
			}
		}
		if got := column(t, e, `SELECT count(*)::text FROM pg_proc p, aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) x WHERE p.oid = $1::regprocedure AND x.grantee = 0`, fn); got[0] != "0" {
			t.Errorf("%s executable by PUBLIC", fn)
		}
	}
}
