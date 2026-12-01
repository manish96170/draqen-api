//go:build dbtest

package security

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// Second-pass review mutations: each is a leak the suite once accepted with zero failures; all must now be reported.

func TestR2Mutations(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"using true", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING (true) WITH CHECK (` + using + `)`, "workspace_sync: tenant B reads"},
		{"current user", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING ((` + using + ` OR current_user = 'draqen_app') AND nullif(current_setting('app.workspace_id', true), '') IS NOT NULL) WITH CHECK (` + using + `)`, "workspace_sync: tenant B reads"},
		{"view definer", `CREATE VIEW public.review_view AS SELECT * FROM public.workspace_sync; GRANT SELECT ON public.review_view TO PUBLIC`, "public.review_view: relation of kind v"},
		{"definer", `CREATE FUNCTION public.review_func() RETURNS bigint LANGUAGE sql SECURITY DEFINER AS $$ SELECT count(*) FROM public.workspace_sync $$`, "review_func(): SECURITY DEFINER"},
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

func TestR2MixedNullLeak(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	sql := `CREATE TABLE public.mixed_null (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, x text, y text); ALTER TABLE public.mixed_null ENABLE ROW LEVEL SECURITY; ALTER TABLE public.mixed_null FORCE ROW LEVEL SECURITY; CREATE POLICY p ON public.mixed_null USING ((` + using + ` OR (x IS NULL AND y IS NOT NULL)) AND nullif(current_setting('app.workspace_id',true),'') IS NOT NULL) WITH CHECK (` + using + `)`
	if err := e.owner(sql); err != nil {
		t.Fatal(err)
	}
	r := runSuite(context.Background(), e)
	err := inTx(e.pool, wsA, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.mixed_null (workspace_id,x,y) VALUES ($1,NULL,'leak')`, wsA)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := count(e, wsB, `SELECT count(*) FROM public.mixed_null WHERE workspace_id=$1`, wsA)
	t.Logf("suite=%s failures=%v B reads injected mixed row=%d err=%v", r, r.fails, n, err)
	if n == 0 || err != nil {
		t.Fatal("leak not demonstrated")
	}
	var copyOut bytes.Buffer
	err = inTx(e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyTo(ctx, &copyOut, `COPY public.mixed_null TO STDOUT`)
		return err
	})
	t.Logf("COPY TO tenant B leaks A=%v state=%s", strings.Contains(copyOut.String(), wsA), state(err))
	if err != nil || !strings.Contains(copyOut.String(), wsA) {
		t.Fatal("COPY leak not demonstrated")
	}
	if len(r.fails) == 0 {
		t.Error("suite accepted mixed-null leaking policy")
	}
}
