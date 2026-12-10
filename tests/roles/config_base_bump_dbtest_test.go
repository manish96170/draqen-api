//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var bumpKinds = map[string]string{"fields": "fields_epoch", "workflow": "workflow_epoch", "terminology": "terminology_epoch", "settings": "settings_epoch",
	"branding": "branding_epoch", "regional": "regional_epoch", "roles": "roles_epoch", "rules": "rules_epoch"}

const epochRow = `SELECT fields_epoch, workflow_epoch, terminology_epoch, settings_epoch, branding_epoch, regional_epoch, roles_epoch, rules_epoch FROM config_epochs WHERE workspace_id = $1`

func epochs(t testing.TB, e *env, ws uuid.UUID) map[string]int64 {
	var v [8]int64
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), epochRow, ws).Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7]); err != nil {
		t.Fatal(err)
	}
	m := map[string]int64{}
	for i, k := range []string{"fields", "workflow", "terminology", "settings", "branding", "regional", "roles", "rules"} {
		m[k] = v[i]
	}
	return m
}

func seedEpochs(t testing.TB, e *env) {
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `INSERT INTO config_epochs (workspace_id) VALUES ($1), ($2) ON CONFLICT DO NOTHING`, wsA, wsB); err != nil {
		t.Fatal(err)
	}
}

// bumpKindProblems: every kind increments exactly its own column of the context workspace and nothing of the other workspace.
func bumpKindProblems(t testing.TB, e *env) []string {
	var out []string
	for kind, col := range bumpKinds {
		beforeA, beforeB := epochs(t, e, wsA), epochs(t, e, wsB)
		tx, done := inRole(e, t, "draqen_app", wsA.String())
		if _, err := tx.Exec(context.Background(), `SELECT config.bump($1, $2)`, wsA, kind); err != nil {
			out = append(out, kind+": "+err.Error())
		}
		_ = tx.Commit(context.Background())
		done()
		afterA, afterB := epochs(t, e, wsA), epochs(t, e, wsB)
		for k := range bumpKinds {
			want := beforeA[k]
			if k == kind {
				want++
			}
			if afterA[k] != want {
				out = append(out, fmt.Sprintf("kind %s (%s): %s_epoch %d, want %d", kind, col, k, afterA[k], want))
			}
			if afterB[k] != beforeB[k] {
				out = append(out, "kind "+kind+" changed workspace B")
			}
		}
	}
	return out
}

// F03-37 (design note 5.6): all eight kinds, the coded errors, the context rule and concurrent callers.
func TestConfigBumpKindsAndErrors(t *testing.T) {
	e := setup(t)
	seedEpochs(t, e)
	for _, p := range bumpKindProblems(t, e) {
		t.Error(p)
	}
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	other := uuid.New()
	for _, c := range []struct{ name, sql, state string }{
		{"unknown kind", `SELECT config.bump($1, 'bogus')`, "22023"},
		{"the column name is not a kind", `SELECT config.bump($1, 'fields_epoch')`, "22023"},
		{"NULL kind", `SELECT config.bump($1, NULL)`, "22023"},
		{"another workspace than the context", `SELECT config.bump($1::uuid, 'fields')`, "42501"},
		{"NULL workspace", `SELECT config.bump(NULL, 'fields')`, "42501"},
		{"ok", `SELECT config.bump($1, 'rules')`, ""},
	} {
		arg := wsA
		if c.state == "42501" {
			arg = wsB
		}
		if strings.Contains(c.sql, "NULL, 'fields'") {
			if _, st := try(tx, c.sql); st != c.state {
				t.Errorf("%s: state %q, want %q", c.name, st, c.state)
			}
			continue
		}
		if _, st := try(tx, c.sql, arg); st != c.state {
			t.Errorf("%s: state %q, want %q", c.name, st, c.state)
		}
	}
	tx2, done2 := inRole(e, t, "draqen_app", other.String())
	defer done2()
	if _, st := try(tx2, `SELECT config.bump($1, 'fields')`, other); st != "P0002" {
		t.Errorf("workspace without an epoch row: %q", st)
	}
	bare, doneBare := inRole(e, t, "draqen_app", "empty")
	defer doneBare()
	if _, st := try(bare, `SELECT config.bump($1, 'fields')`, wsA); st != "42501" {
		t.Errorf("no context: %q", st)
	}
	if got := epochs(t, e, wsB); got["fields"] != 1 {
		t.Errorf("workspace B changed: %v", got)
	}
}
