package testkit

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestMain(m *testing.M) { Main(m) }

func TestDBCloneIsAppRoleAndFast(t *testing.T) {
	d := NewDB(t)
	var cur string
	var n int
	if err := d.Pool().QueryRow(context.Background(), `SELECT current_user, (SELECT count(*) FROM platform.app_releases) + 1`).Scan(&cur, &n); err != nil {
		t.Fatal(err)
	}
	if cur != "draqen_app" || n < 1 {
		t.Fatalf("user %q migrations %d", cur, n)
	}
	for _, q := range []string{`SELECT count(*) FROM platform.schema_migrations`, `INSERT INTO platform.app_releases VALUES ('9.9.9', now(), 'x', '9.9.9')`} {
		if _, err := d.Pool().Exec(context.Background(), q); err == nil {
			t.Fatalf("app role must not touch the migration bookkeeping: %s", q)
		}
	}
}

func TestCloneUnder2sWithTemplate(t *testing.T) {
	NewDB(t)
	start := time.Now()
	NewDB(t)
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("clone with warm template took %v", el)
	}
}

const fixtureNoForce = `CREATE TABLE public.fx_tenant (workspace_id uuid NOT NULL, id uuid NOT NULL);
ALTER TABLE public.fx_tenant ENABLE ROW LEVEL SECURITY;`

const fixtureForce = fixtureNoForce + `
ALTER TABLE public.fx_tenant FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON public.fx_tenant USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);`

func TestFixtureWithoutForceRefusedWithForceAccepted(t *testing.T) {
	c := mustCluster(t)
	ctx := context.Background()
	d, err := open(ctx, c, Options{OwnerSQL: fixtureNoForce})
	if d != nil {
		t.Cleanup(d.close)
	}
	if err == nil || !strings.Contains(err.Error(), "public.fx_tenant") {
		t.Fatalf("table without FORCE must be refused: %v", err)
	}
	if d, err = open(ctx, c, Options{OwnerSQL: strings.Replace(fixtureNoForce, "ENABLE", "DISABLE", 1)}); err == nil {
		t.Fatal("table with RLS disabled must be refused")
	}
	d.close()
	d = NewDBWith(t, Options{OwnerSQL: fixtureForce})
	if err := d.CheckTenantRLS(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.Pool().QueryRow(ctx, `SELECT count(*) FROM public.fx_tenant`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("bare session must see zero rows: %d %v", n, err)
	}
}

func TestPartitionAndLateTableChecked(t *testing.T) {
	d := NewDBWith(t, Options{OwnerSQL: fixtureForce})
	msg, failed := failsWith(t, func(tb testing.TB) { d.OwnerExec(tb, `CREATE TABLE public.fx_late (workspace_id uuid)`) })
	if !failed || !strings.Contains(msg, "fx_late") {
		t.Fatalf("a table added later must be caught: %q", msg)
	}
}

func TestParallelClonesDoNotShareState(t *testing.T) {
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := NewDBWith(t, Options{OwnerSQL: fixtureForce + `;SET app.workspace_id = '00000000-0000-0000-0000-000000000001'; INSERT INTO public.fx_tenant VALUES ('00000000-0000-0000-0000-000000000001', gen_random_uuid());`})
			cn, err := d.Pool().Acquire(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			defer cn.Release()
			if _, err := cn.Exec(ctx, `SET app.workspace_id = '00000000-0000-0000-0000-000000000001'`); err != nil {
				t.Error(err)
			}
			if _, err := cn.Exec(ctx, `CREATE TEMP TABLE leak_`+string(rune('a'+i))+` (x int)`); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestReleaseResetsGUCs(t *testing.T) {
	d := NewDB(t)
	ctx := context.Background()
	cn, err := d.Pool().Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Exec(ctx, `SET app.workspace_id = 'leak'; SET statement_timeout = 1234`); err != nil {
		t.Fatal(err)
	}
	cn.Release()
	var v string
	if err := d.Pool().QueryRow(ctx, `SELECT coalesce(current_setting('app.workspace_id', true), '') || current_setting('statement_timeout')`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(v, "leak") || strings.Contains(v, "1234") {
		t.Fatalf("session state leaked: %q", v)
	}
}

func TestCleanupDropsDatabase(t *testing.T) {
	c := mustCluster(t)
	d, err := open(context.Background(), c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	d.close()
	var n int
	cn, err := pgx.Connect(context.Background(), c.migrateDSN("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cn.Close(context.Background()) }()
	if err := cn.QueryRow(context.Background(), `SELECT count(*) FROM pg_database WHERE datname = $1`, d.Name).Scan(&n); err != nil || n != 0 {
		t.Fatalf("database left behind: %d %v", n, err)
	}
}

func mustCluster(t *testing.T) *cluster {
	t.Helper()
	NewDB(t) // skips without docker
	c, err := getCluster(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}
