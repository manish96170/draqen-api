//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// idExpr stands for the UUID the caller supplies: the id columns of drafts and versions have no default.
const idExpr = `md5(random()::text || clock_timestamp()::text)::uuid`

const (
	insEpoch   = `INSERT INTO config_epochs (workspace_id) VALUES ($1)`
	insDraft   = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, document, status, created_by_id, updated_by_id) VALUES (` + idExpr + `, $1, $2, $3, '{}'::jsonb, $4, $5, $5)`
	insVersion = `INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, source, checksum) VALUES (` + idExpr + `, $1, $2, $3, $4, '{}'::jsonb, $5, 'x')`
)

type cfgTry struct {
	name, sql string
	args      []any
	rows      int64
	state     string
}

func runTries(t *testing.T, e *env, ws uuid.UUID, tries []cfgTry) {
	t.Helper()
	tx, done := inRole(e, t, "draqen_app", ws.String())
	defer done()
	for _, c := range tries {
		if rows, st := try(tx, c.sql, c.args...); rows != c.rows || st != c.state {
			t.Errorf("%s: rows %d state %q, want %d %q", c.name, rows, st, c.rows, c.state)
		}
	}
}

// F00-U105: the checks and unique indexes of the three config tables, as the app role writes them.
func TestConfigTablesConstraints(t *testing.T) {
	e := setup(t)
	u, s := uuid.New(), uuid.New()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `INSERT INTO config_epochs (workspace_id) VALUES ($1), ($2)`, wsA, wsB); err != nil {
		t.Fatal(err)
	}
	var vB uuid.UUID
	if err := su.QueryRow(context.Background(), `INSERT INTO config_versions (id, workspace_id, domain, version, snapshot, checksum) VALUES (`+idExpr+`, $1, 'fields', 1, '{}', 'x') RETURNING id`, wsB).Scan(&vB); err != nil {
		t.Fatal(err)
	}
	big := func(n int) string { return fmt.Sprintf(`SELECT to_jsonb(repeat('a', %d))`, n) }
	runTries(t, e, wsA, []cfgTry{
		{"second epoch row of the workspace", insEpoch, []any{wsA}, 0, "23505"},
		{"epoch row of another workspace", insEpoch, []any{wsB}, 0, "42501"},
		{"epoch zero", `UPDATE config_epochs SET fields_epoch = 0`, nil, 0, "23514"},
		{"bump", `UPDATE config_epochs SET rules_epoch = rules_epoch + 1`, nil, 1, ""},
		{"update of the key", `UPDATE config_epochs SET workspace_id = gen_random_uuid()`, nil, 0, "42501"},
		{"epoch delete", `DELETE FROM config_epochs`, nil, 0, "42501"},
		{"draft delete reaches no other workspace", `DELETE FROM config_drafts`, nil, 0, ""},
		{"unknown draft domain", insDraft, []any{wsA, "bogus", nil, "open", u}, 0, "23514"},
		{"version-only domain is a draft domain", insDraft, []any{wsA, "blueprint", s, "open", u}, 1, ""},
		{"unknown draft status", insDraft, []any{wsA, "fields", nil, "bogus", u}, 0, "23514"},
		{"document at the limit", `INSERT INTO config_drafts (id, workspace_id, domain, document, created_by_id, updated_by_id) SELECT ` + idExpr + `, $1, 'fields', (` + big(4999998) + `), $2, $2`, []any{wsA, u}, 1, ""},
		{"document over the limit", `INSERT INTO config_drafts (id, workspace_id, domain, document, created_by_id, updated_by_id) SELECT ` + idExpr + `, $1, 'fields', (` + big(4999999) + `), $2, $2`, []any{wsA, u}, 0, "23514"},
		{"negative base version", `INSERT INTO config_drafts (id, workspace_id, domain, document, base_version, created_by_id, updated_by_id) VALUES (` + idExpr + `, $1, 'fields', '{}', -1, $2, $2)`, []any{wsA, u}, 0, "23514"},
		{"draft without author", `INSERT INTO config_drafts (id, workspace_id, domain, document) VALUES (` + idExpr + `, $1, 'fields', '{}')`, []any{wsA}, 0, "23502"},
		{"draft of another workspace", insDraft, []any{wsB, "fields", nil, "open", u}, 0, "42501"},
		{"published version that does not exist", `INSERT INTO config_drafts (id, workspace_id, domain, document, published_version_id, created_by_id, updated_by_id) VALUES (` + idExpr + `, $1, 'fields', '{}', gen_random_uuid(), $2, $2)`, []any{wsA, u}, 0, "23503"},
		{"published version of another workspace", `INSERT INTO config_drafts (id, workspace_id, domain, document, published_version_id, created_by_id, updated_by_id) VALUES (` + idExpr + `, $1, 'fields', '{}', $3, $2, $2)`, []any{wsA, u, vB}, 0, "23503"},
		{"version domain blueprint", insVersion, []any{wsA, "blueprint", nil, 1, "publish"}, 0, "23514"},
		{"version source", insVersion, []any{wsA, "fields", nil, 1, "bogus"}, 0, "23514"},
		{"version zero", insVersion, []any{wsA, "fields", nil, 0, "publish"}, 0, "23514"},
		{"version of another workspace", insVersion, []any{wsB, "fields", nil, 7, "publish"}, 0, "42501"},
		{"version of the own workspace", insVersion, []any{wsA, "fields", nil, 1, "publish"}, 1, ""},
		{"version update", `UPDATE config_versions SET comment = 'x'`, nil, 0, "42501"},
		{"version delete reaches no other workspace", `DELETE FROM config_versions`, nil, 0, ""},
	})
}

// One open draft per subject (a NULL subject counts as one value), a closed draft frees the subject, versions are unique per (domain, subject).
func TestConfigTablesUniqueness(t *testing.T) {
	e := setup(t)
	u, s, s2 := uuid.New(), uuid.New(), uuid.New()
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	run := func(name, sql string, args []any, want string) {
		t.Helper()
		ctx := context.Background()
		_, _ = tx.Exec(ctx, `SAVEPOINT u105`)
		_, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT u105`)
		}
		if sqlState(err) != want {
			t.Errorf("%s: %v, want state %q", name, err, want)
		}
	}
	for _, st := range []string{"open", "publishing", "conflicted"} {
		run("first "+st, insDraft, []any{wsA, "workflow", s, st, u}, "")
		run("second open on a subject with a "+st+" draft", insDraft, []any{wsA, "workflow", s, "open", u}, "23505")
		run("discard", `UPDATE config_drafts SET status = 'discarded'`, nil, "")
	}
	run("a discarded draft frees the subject", insDraft, []any{wsA, "workflow", s, "open", u}, "")
	run("another subject", insDraft, []any{wsA, "workflow", s2, "open", u}, "")
	run("another domain, same subject", insDraft, []any{wsA, "rules", s, "open", u}, "")
	run("published drafts repeat", insDraft, []any{wsA, "rules", s, "published", u}, "")
	run("first NULL subject", insDraft, []any{wsA, "fields", nil, "open", u}, "")
	run("second NULL subject", insDraft, []any{wsA, "fields", nil, "open", u}, "23505")
	run("NULL subject of another domain", insDraft, []any{wsA, "roles", nil, "open", u}, "")
	run("first version", insVersion, []any{wsA, "fields", nil, 1, "publish"}, "")
	run("repeat of a NULL-subject version", insVersion, []any{wsA, "fields", nil, 1, "restore"}, "23505")
	run("next version", insVersion, []any{wsA, "fields", nil, 2, "publish"}, "")
	run("same number, another domain", insVersion, []any{wsA, "roles", nil, 1, "publish"}, "")
	run("same number, with a subject", insVersion, []any{wsA, "fields", s, 1, "import"}, "")
	run("repeat with a subject", insVersion, []any{wsA, "fields", s, 1, "system"}, "23505")
}
