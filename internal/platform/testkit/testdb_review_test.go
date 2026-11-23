package testkit

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// recTB records a Fatalf (and stops the calling goroutine) so a test can assert that a helper refuses.
type recTB struct {
	testing.TB
	msg  string
	done chan struct{}
}

func (r *recTB) Helper() {}
func (r *recTB) Fatalf(f string, a ...any) {
	r.msg = fmt.Sprintf(f, a...)
	close(r.done)
	runtime.Goexit()
}

func failsWith(t *testing.T, fn func(tb testing.TB)) (string, bool) {
	r := &recTB{TB: t, done: make(chan struct{})}
	go func() {
		defer func() {
			select {
			case <-r.done:
			default:
				close(r.done)
			}
		}()
		fn(r)
	}()
	<-r.done
	return r.msg, r.msg != ""
}

func rootConn(t *testing.T, c *cluster, db string) *pgx.Conn {
	t.Helper()
	cn, err := pgx.Connect(context.Background(), c.dsn("postgres", c.rootPW, db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cn.Close(context.Background()) })
	return cn
}

func execAll(t *testing.T, cn *pgx.Conn, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := cn.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// B01: draqen_app must be refused when it can enter, directly or through another role, any role that owns objects.
func TestAppRoleRefusesTableOwnerMembership(t *testing.T) {
	c := mustCluster(t)
	d := NewDB(t)
	sfx := randHex(4)
	root := rootConn(t, c, d.Name)
	own, mid := "dq_rown_"+sfx, "dq_rmid_"+sfx
	execAll(t, root, `CREATE ROLE `+own+` NOLOGIN NOSUPERUSER NOBYPASSRLS`, `CREATE ROLE `+mid+` NOLOGIN`,
		`CREATE TABLE public.rown_t (workspace_id uuid)`, `ALTER TABLE public.rown_t OWNER TO `+own,
		`GRANT `+own+` TO `+mid+` WITH INHERIT FALSE, SET TRUE`)
	defer func() {
		execAll(t, root, `REVOKE `+mid+` FROM draqen_app`, `DROP TABLE public.rown_t`, `DROP ROLE `+mid, `DROP ROLE `+own)
	}()
	for name, g := range map[string]string{"direct": `GRANT ` + own + ` TO draqen_app WITH INHERIT FALSE, SET TRUE`,
		"transitive": `GRANT ` + mid + ` TO draqen_app WITH INHERIT TRUE, SET FALSE`,
		"set-only":   `GRANT ` + own + ` TO draqen_app WITH INHERIT FALSE, SET TRUE`} {
		execAll(t, root, g)
		cn, err := pgx.Connect(context.Background(), d.DSN())
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckAppRole(context.Background(), cn); err == nil {
			t.Errorf("%s: a membership that reaches a table-owner role must be refused", name)
		}
		_ = cn.Close(context.Background())
		execAll(t, root, `REVOKE `+own+` FROM draqen_app`)
		_, _ = root.Exec(context.Background(), `REVOKE `+mid+` FROM draqen_app`)
	}
	for _, a := range []string{"CREATEROLE", "CREATEDB", "REPLICATION"} {
		execAll(t, root, `ALTER ROLE draqen_app `+a)
		cn, _ := pgx.Connect(context.Background(), d.DSN())
		if err := CheckAppRole(context.Background(), cn); err == nil {
			t.Errorf("attribute %s must be refused", a)
		}
		_ = cn.Close(context.Background())
		execAll(t, root, `ALTER ROLE draqen_app NO`+a)
	}
}

// B02: fixture DDL through OwnerExec must not leave a tenant table without FORCE RLS.
func TestOwnerExecRefusesTenantTableWithoutRLS(t *testing.T) {
	d := NewDB(t)
	msg, failed := failsWith(t, func(tb testing.TB) {
		d.OwnerExec(tb, `CREATE TABLE public.b02_t (workspace_id uuid); INSERT INTO public.b02_t VALUES (gen_random_uuid())`)
	})
	if !failed || !strings.Contains(msg, "FORCE ROW LEVEL SECURITY") {
		t.Fatalf("OwnerExec must fail on a tenant table without FORCE RLS, got %q", msg)
	}
}

// M02: PostgreSQL error text is untrusted fixture content and must not reach the log.
func TestOwnerExecErrorCarriesSQLStateOnly(t *testing.T) {
	d := NewDB(t)
	msg, failed := failsWith(t, func(tb testing.TB) {
		d.OwnerExec(tb, `DO $$ BEGIN RAISE EXCEPTION 'review-marker-sensitive'; END $$`)
	})
	if !failed || strings.Contains(msg, "review-marker-sensitive") || !strings.Contains(msg, "P0001") {
		t.Fatalf("want SQLSTATE only, got %q", msg)
	}
}

// B03: the test grants follow the DEC-1 matrix: outbox has no tenant SELECT and no DELETE.
func TestAppGrantsFollowAppendOnlyMatrix(t *testing.T) {
	d := NewDBWith(t, Options{OwnerSQL: `CREATE TABLE public.outbox (workspace_id uuid NOT NULL, id int);
ALTER TABLE public.outbox ENABLE ROW LEVEL SECURITY; ALTER TABLE public.outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON public.outbox USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`})
	ctx := context.Background()
	for _, q := range []string{`SELECT count(*) FROM public.outbox`, `DELETE FROM public.outbox`, `UPDATE public.outbox SET id = 1`} {
		if _, err := d.Pool().Exec(ctx, q); err == nil {
			t.Errorf("draqen_app must be denied: %s", q)
		}
	}
}
