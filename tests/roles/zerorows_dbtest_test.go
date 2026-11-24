//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func (e *env) zeroRows(t testing.TB, user string) (leaks []string, checked, refused int) {
	t.Helper()
	c := e.conn(t, user, "draqen")
	ctx := context.Background()
	for _, tbl := range e.tenantTables(t) {
		var n int
		err := c.QueryRow(ctx, `SELECT count(*) FROM public.`+tbl).Scan(&n)
		switch {
		case sqlState(err) == "42501":
			refused++
		case err != nil:
			t.Fatalf("%s as %s: %v", tbl, user, err)
		case n != 0:
			leaks = append(leaks, tbl)
		}
		checked++
		for _, w := range []string{`DELETE FROM public.` + tbl, `UPDATE public.` + tbl + ` SET workspace_id = workspace_id`} {
			tag, err := c.Exec(ctx, w)
			if err != nil && sqlState(err) != "42501" {
				t.Fatalf("%s as %s: %v", w, user, err)
			}
			if err == nil && tag.RowsAffected() != 0 {
				leaks = append(leaks, w)
			}
		}
	}
	return leaks, checked, refused
}

var systemPaths = map[string]bool{"jobs": true, "outbox": true, "consumer_inbox": true, "audit_log": true, "daily_job_runs": true, "rate_limit_buckets": true}

func filterSystemPaths(leaks []string) []string {
	var out []string
	for _, l := range leaks {
		base := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(l, "DELETE FROM public."), "UPDATE public."), " ")
		base = strings.Fields(base)[0]
		if systemPaths[base] || strings.HasPrefix(base, "outbox_") || strings.HasPrefix(base, "consumer_inbox_") || strings.HasPrefix(base, "audit_log_") {
			continue
		}
		out = append(out, l)
	}
	return out
}

func TestZeroRowsBareSessionEveryTenantTable(t *testing.T) {
	e := setup(t)
	e.seed(t)
	su := e.conn(t, "postgres", "draqen")
	for tbl := range seeds {
		var n int
		if err := su.QueryRow(context.Background(), `SELECT count(*) FROM public.`+tbl).Scan(&n); err != nil || n < 2 {
			t.Fatalf("the seed of %s left %d rows (%v): the suite would pass vacuously", tbl, n, err)
		}
	}
	for _, user := range []string{"draqen_app", "draqen_system", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		leaks, checked, refused := e.zeroRows(t, user)
		if user == "draqen_system" {
			leaks = filterSystemPaths(leaks)
		}
		if len(leaks) > 0 {
			t.Errorf("%s leaks in a bare session: %v", user, leaks)
		}
		t.Logf("%s: %d tenant relations attacked (%d refused by privilege, %d answered zero rows)", user, checked, refused, checked-refused)
	}
	// with a context the app sees exactly its own workspace, and cannot write another one
	c := e.conn(t, "draqen_app", "draqen")
	ctx := context.Background()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatal(err)
	}
	var mine, other int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id <> $1) FROM jobs`, wsA).Scan(&mine, &other); err != nil || mine != 1 || other != 0 {
		t.Fatalf("with context A: own=%d other=%d err=%v", mine, other, err)
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind) VALUES (gen_random_uuid(), $1, 'jobs-bulk', 'event.dispatch')`, wsB); sqlState(err) != "42501" {
		t.Fatalf("writing workspace B under context A: %v", err)
	}
}

func TestZeroRowsSuiteKillsPolicyMutations(t *testing.T) {
	e := setup(t)
	e.seed(t)
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct{ brk, fix string }{
		{`CREATE POLICY open ON jobs USING (true)`, `DROP POLICY open ON jobs`},
		{`GRANT SELECT ON feature_flags TO draqen_app; CREATE POLICY open ON feature_flags TO draqen_app USING (true)`, `DROP POLICY open ON feature_flags; REVOKE SELECT ON feature_flags FROM draqen_app`},
		{`GRANT SELECT ON rate_limit_buckets TO draqen_app; CREATE POLICY open ON rate_limit_buckets TO draqen_app USING (true)`, `DROP POLICY open ON rate_limit_buckets; REVOKE SELECT ON rate_limit_buckets FROM draqen_app`},
		{`ALTER TABLE outbox DISABLE ROW LEVEL SECURITY; GRANT SELECT ON outbox TO draqen_app`, `ALTER TABLE outbox ENABLE ROW LEVEL SECURITY; REVOKE SELECT ON outbox FROM draqen_app`},
	} {
		if _, err := su.Exec(context.Background(), m.brk, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("%s: %v", m.brk, err)
		}
		leaks, _, _ := e.zeroRows(t, "draqen_app")
		if _, err := su.Exec(context.Background(), m.fix, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("%s: %v", m.fix, err)
		}
		if len(leaks) == 0 {
			t.Errorf("mutation %q was not caught by the zero-rows suite", m.brk)
		}
	}
	if leaks, _, _ := e.zeroRows(t, "draqen_app"); len(leaks) > 0 {
		t.Fatalf("not restored: %v", leaks)
	}
}
