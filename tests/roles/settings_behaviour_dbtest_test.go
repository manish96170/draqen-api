//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

const seedFlagDef = `INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes) VALUES ('seed.flag', 'seed', 'bool', '{"type":"boolean"}', 'false', '{workspace,team}') ON CONFLICT DO NOTHING`

// the keys of the behaviour checks: scopes, lockable and the value type decide which writes the trigger must refuse
const testDefs = `INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes, lockable) VALUES
 ('tst.count', 'tst', 'int', '{"type":"integer"}', '1', '{workspace}', true), ('tst.fixed', 'tst', 'string', '{"type":"string"}', '"a"', '{workspace}', false),
 ('tst.ref', 'tst', 'uuid_ref', '{}', 'null', '{workspace,user}', true), ('tst.blob', 'tst', 'json', '{}', '{}', '{workspace}', true),
 ('tst.multi', 'tst', 'bool', '{}', 'false', '{workspace,team,project,role,user}', true),
 ('tst.mode', 'tst', 'enum', '{"enum":["a","b"]}', '"a"', '{workspace}', true) ON CONFLICT DO NOTHING`

// state is the GUC state of a session: "" (never set), "empty", or a workspace id.
func inRole(e *env, t testing.TB, role, state string) (pgx.Tx, func()) {
	ctx := context.Background()
	if _, err := e.conn(t, "postgres", "draqen").Exec(ctx, testDefs); err != nil {
		t.Fatalf("test keys: %v", err)
	}
	tx, err := e.conn(t, role, "draqen").Begin(ctx)
	if err != nil {
		t.Fatalf("%s: %v", role, err)
	}
	switch {
	case state == "":
	case state == "empty" || role != "draqen_app":
		if state == "empty" {
			state = ""
		}
		_, err = tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, state)
	default:
		_, err = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, state)
	}
	if err != nil {
		t.Fatalf("context %q as %s: %v", state, role, err)
	}
	return tx, func() { _ = tx.Rollback(ctx) }
}

// try runs one statement in a savepoint and rolls it back: the rows affected, or the SQLSTATE of the refusal.
func try(tx pgx.Tx, sql string, args ...any) (int64, string) {
	ctx := context.Background()
	_, _ = tx.Exec(ctx, `SAVEPOINT u96`)
	defer func() { _, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT u96`) }()
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, sqlState(err)
	}
	return tag.RowsAffected(), ""
}

func tenantWritesCheck(e *env, t testing.TB) string {
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	ins := `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value) VALUES ($1, 'workspace', $1, 'tst.count', '5')`
	var bad string
	if _, st := try(tx, ins, wsB); st != "42501" {
		bad += "insert for B: " + st + "; "
	}
	if n, st := try(tx, ins, wsA); n != 1 || st != "" {
		bad += fmt.Sprintf("own insert: %d %s; ", n, st)
	}
	for _, q := range []string{`UPDATE settings SET value = 'false' WHERE workspace_id = $1 AND key = 'seed.flag'`, `DELETE FROM settings WHERE workspace_id = $1 AND key = 'seed.flag'`} {
		if n, st := try(tx, q, wsA); n != 1 || st != "" {
			bad += fmt.Sprintf("%s own: %d %s; ", q, n, st)
		}
	}
	for _, q := range []string{`UPDATE settings SET value = 'false' WHERE workspace_id = $1`, `DELETE FROM settings WHERE workspace_id = $1`} {
		if n, st := try(tx, q, wsB); n != 0 || st != "" {
			bad += fmt.Sprintf("%s foreign: %d %s; ", q, n, st)
		}
	}
	for _, c := range []string{"id", "workspace_id", "scope_type", "scope_id", "key"} {
		if _, st := try(tx, `UPDATE settings SET `+c+` = `+c); st != "42501" {
			bad += "update of " + c + ": " + st + "; "
		}
	}
	if _, st := try(tx, `TRUNCATE settings`); st != "42501" {
		bad += "truncate: " + st + "; "
	}
	return bad
}

func registryCheck(e *env, t testing.TB) string {
	var bad string
	app, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	if n, st := try(app, `SELECT 1 FROM setting_defs`); st != "" || n < 1 {
		bad += "app cannot read the registry; "
	}
	for _, q := range []string{`INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes) VALUES ('x.y', 'x', 'bool', '{}', 'true', '{workspace}')`,
		`UPDATE setting_defs SET category = 'z'`, `DELETE FROM setting_defs`, `TRUNCATE setting_defs`} {
		if _, st := try(app, q); st != "42501" {
			bad += "app " + q[:12] + ": " + st + "; "
		}
	}
	sys, done2 := inRole(e, t, "draqen_system", "")
	defer done2()
	for _, q := range []string{`SELECT 1 FROM setting_defs`, `INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes) VALUES ('x.y', 'x', 'bool', '{}', 'true', '{workspace}')`,
		`UPDATE setting_defs SET category = 'z'`, `DELETE FROM setting_defs`, `TRUNCATE setting_defs`, `SELECT 1 FROM settings`} {
		if _, st := try(sys, q); st != "42501" {
			bad += "system " + q[:12] + ": " + st + "; "
		}
	}
	for _, r := range []string{"draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		tx, d := inRole(e, t, r, "")
		for _, rel := range []string{"settings", "setting_defs"} {
			if _, st := try(tx, `SELECT 1 FROM `+rel); st != "42501" {
				bad += r + " reads " + rel + "; "
			}
		}
		d()
	}
	su, err := e.conn(t, "postgres", "draqen").Begin(context.Background())
	if err != nil {
		return "superuser tx: " + err.Error()
	}
	defer su.Rollback(context.Background())
	if _, st := try(su, `DELETE FROM setting_defs WHERE key = 'seed.flag'`); st != "23503" {
		bad += "a key with overrides can be deleted: " + st + "; "
	}
	return bad
}
