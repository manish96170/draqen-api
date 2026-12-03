//go:build dbtest

package roles

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
)

const insSetting = `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value, is_locked, version) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)`

// attempt builds one write attempt as workspace A: scope type, scope id, key, value, locked, version and the SQLSTATE it must end with ("" = accepted).
func attempt(scope string, id any, key, value string, locked bool, version int, want string) [7]any {
	return [7]any{scope, id, key, value, locked, version, want}
}

func constraintsCheck(e *env, t testing.TB) string {
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	other := uuid.New()
	var bad string
	for _, k := range [][7]any{
		attempt("bogus", other, "seed.flag", "true", false, 1, "23514"),
		attempt("workspace", other, "seed.flag", "true", false, 1, "23514"),
		attempt("team", other, "no.such.key", "true", false, 1, "23503"),
		attempt("team", other, "tst.count", "1", false, 1, "23514"),
		attempt("workspace", wsA, "tst.fixed", `"a"`, true, 1, "23514"),
		attempt("workspace", wsA, "seed.flag", `"yes"`, false, 1, "23514"),
		attempt("workspace", wsA, "tst.count", "1.5", false, 1, "23514"),
		attempt("workspace", wsA, "tst.count", `"abc"`, false, 1, "23514"),
		attempt("workspace", wsA, "tst.fixed", "5", false, 1, "23514"),
		attempt("workspace", wsA, "tst.mode", "true", false, 1, "23514"),
		attempt("workspace", wsA, "tst.ref", "7", false, 1, "23514"),
		attempt("workspace", wsA, "tst.ref", `"not-a-uuid"`, false, 1, "23514"),
		attempt("workspace", wsA, "seed.flag", "true", false, 0, "23514"),
		attempt("workspace", wsA, "seed.flag", "true", false, 1, "23505"),
		attempt("workspace", wsA, "tst.count", "7", false, 1, ""),
		attempt("workspace", wsA, "tst.count", "7.0", false, 1, ""),
		attempt("workspace", wsA, "tst.ref", "null", false, 1, ""),
		attempt("workspace", wsA, "tst.ref", `"`+other.String()+`"`, true, 1, ""),
		attempt("workspace", wsA, "tst.blob", `[1, {"a": null}]`, false, 1, ""),
		attempt("workspace", wsA, "tst.count", "7", true, 3, ""),
		// data-model 3.30: team, role and user targets must be validated; no target table exists yet, so every such scope is refused, even for a
		// nonexistent target and even where the key allows the scope (U96-01)
		attempt("team", other, "seed.flag", "true", false, 1, "0A000"),
		attempt("team", wsA, "seed.flag", "true", false, 1, "0A000"),
		attempt("user", other, "tst.ref", "null", false, 1, "0A000"),
		attempt("user", wsB, "tst.ref", "null", false, 1, "0A000"),
		attempt("role", other, "seed.flag", "true", false, 1, "23514"),
		attempt("project", other, "tst.count", "1", false, 1, "23514"),
	} {
		_, st := try(tx, insSetting, wsA, k[0], k[1], k[2], k[3], k[4], k[5])
		if st != k[6] {
			bad += fmt.Sprintf("insert %v %v %v = %v lock=%v: state %q, want %q; ", k[0], "id", k[2], k[3], k[4], st, k[6])
		}
	}
	// a key that registers every scope still cannot write a non-workspace scope: nonexistent, foreign-workspace and own-workspace ids (U96-R2-02)
	for _, sc := range []string{"team", "project", "role", "user"} {
		for _, id := range []any{other, wsA, wsB} {
			if _, st := try(tx, insSetting, wsA, sc, id, "tst.multi", "true", false, 1); st != "0A000" {
				bad += fmt.Sprintf("registered %s scope with id %v: state %q, want 0A000; ", sc, id, st)
			}
		}
	}
	if _, st := try(tx, `UPDATE settings SET value = '"x"' WHERE key = 'seed.flag'`); st != "23514" {
		bad += "update to a wrong type: " + st + "; "
	}
	if _, st := try(tx, `UPDATE settings SET is_locked = true WHERE key = 'seed.flag'`); st != "" {
		bad += "lock of a lockable key: " + st + "; "
	}
	return bad
}
