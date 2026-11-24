//go:build dbtest

package scheduler_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// `go test -tags dbtest ./internal/platform/scheduler` needs docker; with DRAQEN_TEST_REQUIRE_DOCKER=1 a missing docker is a failure.
// The tables come from the real platform migrations. Stand-ins declared here, because the roles migration (U58) is not merged: the roles,
// app.set_context and the system-role grants and policies of daily_job_runs and jobs. Rerun on U58 before merge (see the PR body).
const prelude = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE ROLE draqen_system LOGIN PASSWORD 'syspw' NOSUPERUSER NOBYPASSRLS NOINHERIT;
CREATE SCHEMA app;
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN RETURN QUERY SELECT 1::bigint, 1::bigint; END $f$;`

const grants = `
GRANT SELECT, INSERT ON daily_job_runs TO draqen_system;
CREATE POLICY system_daily ON daily_job_runs TO draqen_system USING (workspace_id = '00000000-0000-0000-0000-000000000000'::uuid) WITH CHECK (workspace_id = '00000000-0000-0000-0000-000000000000'::uuid);
GRANT SELECT (id, workspace_id, queue, kind, group_key, state, created_at, dispatched_at) ON jobs TO draqen_system;
GRANT UPDATE (dispatched_at) ON jobs TO draqen_system;
CREATE POLICY system_jobs ON jobs TO draqen_system USING (true) WITH CHECK (true);`

func startPG(t *testing.T) (admin *pgx.Conn, sys string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-f43b-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw, "-c", "fsync=off", "-c", "max_connections=200")...).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal("no port mapping")
	}
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if admin, err = pgx.Connect(context.Background(), fmt.Sprintf(base, "postgres", pw)); err == nil {
			if _, err = admin.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	ctx := context.Background()
	if _, err := admin.Exec(ctx, prelude); err != nil {
		t.Fatal(err)
	}
	_, files, err := migrate.Load(os.DirFS("../../../db/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		for _, stmt := range f.Up {
			if f.Module == "platform" {
				if _, err := admin.Exec(ctx, stmt); err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
	}
	if _, err := admin.Exec(ctx, grants); err != nil {
		t.Fatal(err)
	}
	return admin, fmt.Sprintf(base, "draqen_system", "syspw")
}

func openDB(t *testing.T, sys string) db.DB { return openPool(t, sys, 20) }

func openPool(t *testing.T, sys string, poolMax int32) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileScheduler, AppDSN: strings.Replace(sys, "draqen_system:syspw", "draqen_app:apppw", 1), SystemDSN: sys, PoolMax: poolMax,
		ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func sched(t *testing.T, q db.DB, ts ...scheduler.Tick) *scheduler.Scheduler {
	t.Helper()
	s, err := scheduler.New(q, ts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
