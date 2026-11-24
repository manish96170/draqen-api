//go:build dbtest

package queue_test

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
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// Integration suite: `go test -tags dbtest ./internal/platform/queue`. It needs docker and postgres:16-alpine and skips otherwise.
// The tables come from the real platform migrations (db/migrations/platform: U06, U80, U07, U81, applied through migrate.Load); the suite
// SKIPS, with the reason, when the U81 file is absent. Only what no merged migration provides is a stand-in, declared here: the roles
// (roles migration, DEC-1), app.set_context, the system-role policy of jobs and the grants. No platform table is created by hand.
const prelude = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE ROLE draqen_system LOGIN PASSWORD 'syspw' NOSUPERUSER NOBYPASSRLS NOINHERIT;
CREATE SCHEMA app;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
          set_config('app.member_type', p_mt, true), set_config('app.actor_type', p_at, true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;`

// grants implements queue.RoleContract: the system role reads lifecycle columns only (never payload or result) and loads a system job's
// payload through ops.system_job_payload; draqen_app reads and finishes tenant rows under ws_isolation.
const grants = `
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_app;
GRANT USAGE ON SCHEMA ops TO draqen_system;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT INSERT ON outbox, change_log TO draqen_app;
GRANT SELECT, INSERT ON jobs TO draqen_app;
GRANT UPDATE (state, run_at, attempts, locked_by, locked_until, heartbeat_at, started_at, finished_at, last_error) ON jobs TO draqen_app, draqen_system;
GRANT SELECT ON job_kinds TO draqen_app, draqen_system;
GRANT SELECT (id, workspace_id, queue, kind, group_key, priority, state, run_at, attempts, max_attempts, backoff_s, locked_by, locked_until, started_at,
  idempotency_key, chain_id, chain_depth, request_id, requested_by_id) ON jobs TO draqen_system;
GRANT INSERT ON jobs TO draqen_system;
CREATE POLICY system_jobs ON jobs TO draqen_system USING (true) WITH CHECK (true);
CREATE FUNCTION ops.system_job_payload(p_id uuid, p_token text) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public
  AS $f$ SELECT payload FROM jobs WHERE id = p_id AND locked_by = p_token AND state = 'running' AND workspace_id IS NULL $f$;
REVOKE ALL ON FUNCTION ops.system_job_payload(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_system;
INSERT INTO job_kinds (key, queue, owner_domain, max_attempts, timeout_s, description, event_kind) VALUES
 ('test.noop', 'jobs-bulk', '06', 5, 60, 't', NULL), ('test.loud', 'jobs-bulk', '06', 3, 60, 't', 'bulk_batch'),
 ('test.two', 'jobs-bulk', '06', 2, 60, 't', NULL), ('rules.run', 'jobs-bulk', '06', 5, 60, 't', NULL), ('test.off', 'jobs-bulk', '06', 5, 60, 't', NULL)
 ON CONFLICT (key) DO NOTHING;
UPDATE job_kinds SET enabled = false WHERE key = 'test.off';`

func loadSchema(ctx context.Context, admin *pgx.Conn) error {
	if _, err := admin.Exec(ctx, prelude); err != nil {
		return err
	}
	_, files, err := migrate.Load(os.DirFS("../../../db/migrations"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Module != "platform" {
			continue
		}
		for _, stmt := range f.Up {
			if _, err := admin.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
		}
	}
	_, err = admin.Exec(ctx, grants)
	return err
}

func hasU81() bool {
	_, err := os.Stat("../../../db/migrations/platform/20260101000300_platform_runtime.sql")
	return err == nil
}

func startPG(t *testing.T) (admin *pgx.Conn, appDSN, sysDSN string) {
	t.Helper()
	if !hasU81() {
		t.Skip("NOT RUN: F00-U81 (db/migrations/platform/20260101000300_platform_runtime.sql) is not merged; the tables jobs and job_kinds do not exist")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u14f2-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw,
		"postgres:16-alpine", "-c", "fsync=off", "-c", "max_connections=300").CombinedOutput(); err != nil {
		t.Skipf("cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Skip("no port mapping")
	}
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if admin, err = pgx.Connect(context.Background(), fmt.Sprintf(base, "postgres", pw)); err == nil {
			if _, err = admin.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Skipf("postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	events.Configure(events.Deps{Catalogue: jobCatalogue})
	if err := loadSchema(context.Background(), admin); err != nil {
		t.Fatal(err)
	}
	return admin, fmt.Sprintf(base, "draqen_app", "apppw"), fmt.Sprintf(base, "draqen_system", "syspw")
}

func openDB(t *testing.T, app, sys string) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: app, SystemDSN: sys, PoolMax: 40,
		ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}
