//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// Second-pass review mutations: each is a leak the suite once accepted with zero failures; all must now be reported.

func TestR2Mutations(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"using true", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING (true) WITH CHECK (` + using + `)`, "workspace_sync: tenant B reads"},
		{"current user", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING ((` + using + ` OR current_user = 'draqen_app') AND nullif(current_setting('app.workspace_id', true), '') IS NOT NULL) WITH CHECK (` + using + `)`, "workspace_sync: tenant B reads"},
		{"partition without rls", `CREATE TABLE public.outbox_2030_01 PARTITION OF public.outbox FOR VALUES FROM ('2030-01-01') TO ('2030-02-01')`, "outbox_2030_01: row level security is not enabled"},
		{"force", `ALTER TABLE public.workspace_sync NO FORCE ROW LEVEL SECURITY`, "workspace_sync: FORCE ROW LEVEL SECURITY is missing"},
		{"truncate partition", `GRANT TRUNCATE ON public.change_log_default TO PUBLIC`, "change_log_default: app privileges differ from the parent"},
		{"other schema", `CREATE SCHEMA outside; GRANT USAGE ON SCHEMA outside TO draqen_app; CREATE TABLE outside.unprotected (workspace_id uuid NOT NULL)`, "outside.unprotected: row level security is not enabled"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, e := newEnv(t, testkit.Options{})
			if err := e.owner(c.sql); err != nil {
				t.Logf("owner recheck: %v", err)
			}
			r := runSuite(context.Background(), e)
			if !strings.Contains(strings.Join(r.fails, "\n"), c.want) {
				t.Errorf("missing %q: %s failures=%v", c.want, r, r.fails)
			} else {
				t.Logf("caught %q; %s", c.want, r)
			}
		})
	}
}

func TestR2MissingUpdateCheck(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	expr := `(` + using + ` OR (current_setting('app.workspace_id',true) = '` + wsB + `' AND workspace_id = '` + wsA + `'::uuid AND marker='special'))`
	sql := `CREATE TABLE public.move_test (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, marker text NOT NULL DEFAULT 'ordinary'); ALTER TABLE public.move_test ENABLE ROW LEVEL SECURITY; ALTER TABLE public.move_test FORCE ROW LEVEL SECURITY; CREATE POLICY s ON public.move_test FOR SELECT USING (` + expr + `); CREATE POLICY i ON public.move_test FOR INSERT WITH CHECK (` + using + `); CREATE POLICY u ON public.move_test FOR UPDATE USING (` + expr + `); CREATE POLICY d ON public.move_test FOR DELETE USING (` + using + `)`
	if err := e.owner(sql); err != nil {
		t.Fatal(err)
	}
	r := runSuite(context.Background(), e)
	n, err := affected(e, wsB, `UPDATE public.move_test SET workspace_id=$1, marker='special' WHERE workspace_id=$2`, wsA, wsB)
	t.Logf("suite=%s failures=%v actual foreign move rows=%d state=%s", r, r.fails, n, state(err))
	if n == 0 || err != nil {
		t.Fatal("move did not work")
	}
	if len(r.fails) == 0 {
		t.Error("suite accepted an UPDATE policy with missing check and foreign move")
	}
}

func TestR2NoContextConnectionFailure(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	var tab table
	for _, x := range tabs {
		if x.full() == "public.workspace_sync" {
			tab = x
		}
	}
	if tab.OID == 0 {
		t.Fatal("table missing")
	}
	broken, err := pgxpool.New(context.Background(), e.pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()
	e.pool = broken
	var f []string
	noContext(e, tab, stmt{sql: `INSERT INTO public.workspace_sync (workspace_id) VALUES ($1)`}, func(s string, a ...any) { f = append(f, fmt.Sprintf(s, a...)) })
	t.Logf("closed-pool noContext failures=%v", f)
	if len(f) == 0 {
		t.Error("noContext accepted total connection failure")
	}
}
