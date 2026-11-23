//go:build dbtest

package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }

func itoa(p uint16) string { return strconv.Itoa(int(p)) }

func TestIntegrationPrivilegedAppDSNIsRefused(t *testing.T) {
	admin, dsn := startPG(t)
	cfg := admin.Config()
	priv := "postgres://postgres:" + cfg.Password + "@" + cfg.Host + ":" + itoa(cfg.Port) + "/postgres?sslmode=disable"
	base := strings.Replace(priv, "postgres:"+cfg.Password, "%s:%s", 1)
	exec := func(stmts ...string) {
		for _, stmt := range stmts {
			if _, err := admin.Exec(context.Background(), stmt); err != nil {
				t.Fatal(stmt, err)
			}
		}
	}
	exec("CREATE ROLE draqen_worker LOGIN PASSWORD 'wpw' NOSUPERUSER NOBYPASSRLS", "GRANT draqen_app TO draqen_worker")
	cases := []struct {
		name, user, pw  string
		setup, teardown []string
	}{
		{"superuser login", "postgres", cfg.Password, nil, nil},
		{"superuser named draqen_system", "draqen_system", "spw", []string{"CREATE ROLE draqen_system LOGIN PASSWORD 'spw' SUPERUSER NOBYPASSRLS"}, []string{"DROP ROLE draqen_system"}},
		{"bypassrls login", "draqen_bypass", "bpw", []string{"CREATE ROLE draqen_bypass LOGIN PASSWORD 'bpw' BYPASSRLS"}, []string{"DROP ROLE draqen_bypass"}},
		{"table owner", "draqen_owneruser", "opw", []string{"CREATE ROLE draqen_owneruser LOGIN PASSWORD 'opw'", "CREATE TABLE owned (x int)", "ALTER TABLE owned OWNER TO draqen_owneruser"}, []string{"DROP TABLE owned", "DROP ROLE draqen_owneruser"}},
		{"inherits a superuser", "draqen_member", "mpw", []string{"CREATE ROLE draqen_member LOGIN PASSWORD 'mpw' INHERIT", "GRANT postgres TO draqen_member"}, []string{"DROP ROLE draqen_member"}},
		{"wrong identity", "draqen_reporting", "rpw", []string{"CREATE ROLE draqen_reporting LOGIN PASSWORD 'rpw'"}, []string{"DROP ROLE draqen_reporting"}},
	}
	ws := uuid.New()
	for _, c := range cases {
		exec(c.setup...)
		d := openPG(t, sprintf(base, c.user, c.pw), pgx.QueryExecModeExec)
		err := d.WithTx(actorCtx(ws, uuid.New()), TxOptions{Retry: -1}, noop)
		if !errors.Is(err, ErrRoleViolation) {
			t.Errorf("%s accepted: %v", c.name, err)
		}
		d.Close()
		exec(c.teardown...)
	}
	d := openPG(t, dsn, pgx.QueryExecModeExec)
	if err := d.WithTx(actorCtx(ws, uuid.New()), TxOptions{}, noop); err != nil {
		t.Fatalf("draqen_app is accepted: %v", err)
	}
	w := openPG(t, sprintf(base, "draqen_worker", "wpw"), pgx.QueryExecModeExec)
	if err := w.WithTx(actorCtx(ws, uuid.New()), TxOptions{}, noop); err != nil {
		t.Fatalf("draqen_worker is accepted: %v", err)
	}
}

func TestIntegrationPrivilegedConnectionCannotReadTwoTenants(t *testing.T) {
	admin, _ := startPG(t)
	cfg := admin.Config()
	priv := "postgres://postgres:" + cfg.Password + "@" + cfg.Host + ":" + itoa(cfg.Port) + "/postgres?sslmode=disable"
	a, b := uuid.New(), uuid.New()
	for _, w := range []uuid.UUID{a, b} {
		if _, err := admin.Exec(context.Background(), "INSERT INTO items VALUES ($1, 1)", w); err != nil {
			t.Fatal(err)
		}
	}
	d := openPG(t, priv, pgx.QueryExecModeExec)
	err := d.Read(actorCtx(a, uuid.New()), func(c context.Context, q Querier) error {
		var n int
		_ = q.QueryRow(c, "SELECT count(*) FROM items").Scan(&n)
		if n > 1 {
			t.Errorf("privileged app DSN saw %d tenants", n)
		}
		return nil
	})
	if !errors.Is(err, ErrRoleViolation) {
		t.Fatalf("must be refused before any tenant statement: %v", err)
	}
}

func TestIntegrationRoleAndGUCResetOnPoolReturn(t *testing.T) {
	admin, dsn := startPG(t)
	ws, user := uuid.New(), uuid.New()
	if _, err := admin.Exec(context.Background(), "INSERT INTO ws VALUES ($1, 1)", ws); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), "INSERT INTO items VALUES ($1, 1)", ws); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), "CREATE ROLE draqen_other NOLOGIN"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), "GRANT draqen_other TO draqen_app"); err != nil {
		t.Fatal(err)
	}
	d := openPG(t, dsn, pgx.QueryExecModeExec) // PoolMax 1: the same backend serves every transaction
	var pid1, pid2 int
	for i, rollback := range []bool{false, true} {
		err := d.WithTx(actorCtx(ws, user), TxOptions{}, func(c context.Context, tx Tx) error {
			var pid int
			if _, err := tx.Exec(c, "SET LOCAL ROLE draqen_other"); err != nil {
				return err
			}
			_ = tx.QueryRow(c, "SELECT pg_backend_pid()").Scan(&pid)
			if i == 0 {
				pid1 = pid
			} else {
				pid2 = pid
			}
			if rollback {
				return errBoom
			}
			return nil
		})
		if rollback != errors.Is(err, errBoom) {
			t.Fatal(err)
		}
	}
	err := d.Read(actorCtx(ws, user), func(c context.Context, q Querier) error {
		var cu, gucWS string
		var pid int
		_ = q.QueryRow(c, "SELECT current_user, pg_backend_pid()").Scan(&cu, &pid)
		_ = q.QueryRow(c, "SELECT current_setting('app.workspace_id', true)").Scan(&gucWS)
		if cu != "draqen_app" || pid != pid1 || pid != pid2 || gucWS != ws.String() {
			t.Errorf("role=%s pids=%d/%d/%d guc=%s", cu, pid1, pid2, pid, gucWS)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertBareConnection(t, d)
}

func assertBareConnection(t *testing.T, d DB) {
	var cu, g string
	if err := d.Read(context.Background(), func(c context.Context, q Querier) error { return nil }); !errors.Is(err, ErrNoActor) {
		t.Fatal(err)
	}
	conn, err := d.(*impl).primary.querier(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(context.Background(), "SELECT current_user, coalesce(current_setting('app.workspace_id', true), '')").Scan(&cu, &g); err != nil || cu != "draqen_app" || g != "" {
		t.Fatalf("bare connection after return: role=%s guc=%q %v", cu, g, err)
	}
}
