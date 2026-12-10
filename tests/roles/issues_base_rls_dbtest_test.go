//go:build dbtest

package roles

import (
	"context"
	_ "embed"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed testdata/issues_fixture.sql
var issuesFixture string

// issuesFixtureRows creates the identity and issues rows of wsA and wsB (superuser: RLS off, triggers and keys on).
func (e *env) issuesFixtureRows(t testing.TB) {
	t.Helper()
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []string{wsA.String(), wsB.String()} {
		if _, err := su.Exec(context.Background(), strings.ReplaceAll(issuesFixture, ":WS:", ws)); err != nil {
			t.Fatalf("issues fixture %s: %v", ws, err)
		}
	}
}

// iq is the md5(ws || tag) uuid of the fixture SQL.
func iq(ws uuid.UUID, tag string) uuid.UUID { return idOf(ws, tag) }

// issTx opens a transaction as draqen_app with the context of ws, the user and the member type (the request context of 01 4.5).
func issTx(e *env, t testing.TB, ws uuid.UUID, user any, memberType string) (pgx.Tx, func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.conn(t, "draqen_app", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, $3, 'user', NULL, false)`, ws, user, memberType); err != nil {
		t.Fatalf("context: %v", err)
	}
	return tx, func() { _ = tx.Rollback(ctx) }
}

func issuesTenantTables() []string {
	has := map[string]bool{}
	for _, f := range parseTSV(issuesColumns, 6) {
		if f[1] == "workspace_id" {
			has[f[0]] = true
		}
	}
	var out []string
	for _, n := range issuesTables() {
		if has[n] {
			out = append(out, n)
		}
	}
	return out
}

// issuesRLSProblems: RLS enabled and forced and the DEC-1 policy ws_isolation (the form of config_epochs, the platform reference) on every table, exactly the restrictive guards of the data model,
// the policy of the DEFAULT partition of issue_events absent and its RLS enabled and forced.
func issuesRLSProblems(t testing.TB, e *env) []string {
	var out []string
	ref := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = 'config_epochs'::regclass AND polname = 'ws_isolation'`)
	if len(ref) != 1 {
		return []string{"no reference policy"}
	}
	for _, tbl := range issuesTenantTables() {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "truetrue" {
			out = append(out, tbl+": RLS enabled+forced = "+got[0])
		}
		got := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polcmd = '*' AND polpermissive AND polroles = '{0}'`, tbl)
		if len(got) != 1 || got[0] != ref[0] {
			out = append(out, tbl+": tenant policy "+strings.Join(got, ";"))
		}
	}
	if n := len(issuesTenantTables()); n != 33 {
		out = append(out, "tenant tables: "+string(rune('0'+n/10))+string(rune('0'+n%10)))
	}
	guards := column(t, e, `SELECT c.relname || '|' || p.polname || '|' || p.polpermissive::text || '|' || (p.polroles = ARRAY['draqen_app'::regrole::oid])::text FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
	  WHERE c.relname = ANY($1) AND p.polname <> 'ws_isolation' ORDER BY 1`, issuesTables())
	wantGuards := "attachments|member_type_guard|false|true,comments|member_type_guard|false|true,issue_drafts|private_drafts|false|true,issue_events|member_type_guard|false|true,issue_text_versions|member_type_guard|false|true,issues|security_level_guard|false|true,worklogs|member_type_guard|false|true"
	if strings.Join(guards, ",") != wantGuards {
		out = append(out, "restrictive guards: "+strings.Join(guards, ","))
	}
	if got := column(t, e, `SELECT c.relname || ' ' || c.relrowsecurity::text || c.relforcerowsecurity::text || ' ' || (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid)::text FROM pg_class c WHERE c.relname = 'issue_events_default'`); len(got) != 1 || got[0] != "issue_events_default truetrue 0" {
		out = append(out, "issue_events_default: "+strings.Join(got, ";"))
	}
	return out
}

func TestIssuesRLSEnabledForcedAndPolicy(t *testing.T) {
	e := setup(t)
	for _, p := range issuesRLSProblems(t, e) {
		t.Error(p)
	}
}

// A bare session reads nothing; with a context only the own workspace is visible; a row of another workspace cannot be written, updated or deleted.
func TestIssuesTenantIsolationOfEveryTable(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, tbl := range issuesTenantTables() {
		var a, b int
		if err := su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM `+tbl, wsA, wsB).Scan(&a, &b); err != nil || a == 0 || b == 0 {
			t.Errorf("%s: fixture rows A=%d B=%d (%v)", tbl, a, b, err)
			continue
		}
		bare, doneBare := inRole(e, t, "draqen_app", "empty")
		var n int
		if err := bare.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: bare session sees %d rows (%v)", tbl, n, err)
		}
		doneBare()
		tx, done := idTx(e, t, wsA, iq(wsA, "u1"), true, false)
		var own, other int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM `+tbl, wsA, wsB).Scan(&own, &other); err != nil || own == 0 || other != 0 {
			t.Errorf("%s: context A sees own=%d (fixture %d) other=%d (%v)", tbl, own, a, other, err)
		}
		done()
		raw, doneRaw := idTx(e, t, wsA, nil, true, true)
		if _, st := try(raw, `INSERT INTO `+tbl+` (workspace_id) VALUES ($1)`, wsB); st != "42501" {
			t.Errorf("%s: insert of a row of workspace B as A: state %q, want 42501", tbl, st)
		}
		if rows, st := try(raw, `UPDATE `+tbl+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: update of B rows as A touched %d (state %q)", tbl, rows, st)
		}
		if rows, st := try(raw, `DELETE FROM `+tbl+` WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: delete of B rows as A removed %d (state %q)", tbl, rows, st)
		}
		doneRaw()
	}
}

// The restrictive guards: a customer or guest connection (and one without a member type) never reads an internal comment, attachment, worklog or event, a text version at all, nor the
// drafts of another user; an internal connection reads them all.
func TestIssuesRestrictiveGuards(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	ctx := context.Background()
	u1, u2 := iq(wsA, "u1"), iq(wsA, "u2")
	for _, c := range []struct {
		name, mt string
		user     uuid.UUID
		want     map[string]int
	}{
		{"internal", "internal", u1, map[string]int{"comments": 2, "attachments": 2, "worklogs": 2, "issue_events": 2, "issue_text_versions": 1, "issue_drafts": 1}},
		{"internal, not the draft owner", "internal", iq(wsA, "u3"), map[string]int{"comments": 2, "attachments": 2, "worklogs": 2, "issue_events": 2, "issue_text_versions": 1, "issue_drafts": 0}},
		{"guest", "guest", u2, map[string]int{"comments": 1, "attachments": 1, "worklogs": 1, "issue_events": 1, "issue_text_versions": 0, "issue_drafts": 0}},
		{"customer", "customer", u2, map[string]int{"comments": 1, "attachments": 1, "worklogs": 1, "issue_events": 1, "issue_text_versions": 0, "issue_drafts": 0}},
	} {
		tx, done := issTx(e, t, wsA, c.user, c.mt)
		for tbl, w := range c.want {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil || n != w {
				t.Errorf("%s: %s sees %d rows, want %d (%v)", c.name, tbl, n, w, err)
			}
		}
		done()
	}
	// a customer cannot write an internal comment either
	tx, done := issTx(e, t, wsA, u2, "customer")
	defer done()
	if _, st := try(tx, `INSERT INTO comments (id, workspace_id, issue_id, visibility, body_json, body_text) VALUES (gen_random_uuid(), $1, $2, 'internal', '{}', 'x')`, wsA, iq(wsA, "is1")); st != "42501" {
		t.Errorf("customer writes an internal comment: state %q, want 42501", st)
	}
}
