//go:build dbtest

package events

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Optional integration suite: `go test -tags dbtest ./internal/platform/events`. It needs docker and postgres:16-alpine and skips otherwise.
// The schema is a stand-in shaped like data-model 06 9.2, 9.5, 9.6 and 12.2: the committed db/ddl files do not contain these tables and
// the platform migration (U06) is not merged, so the DDL is loaded here directly. Re-run against the U06 schema once it is on main.
const schemaSQL = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE SCHEMA app; CREATE SCHEMA ops; CREATE SCHEMA audit;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
          set_config('app.member_type', p_mt, true), set_config('app.actor_type', p_at, true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;
CREATE TABLE workspace_sync (workspace_id uuid PRIMARY KEY, last_sync_id bigint NOT NULL DEFAULT 0, updated_at timestamptz NOT NULL DEFAULT now()) WITH (fillfactor = 50);
CREATE FUNCTION ops.next_sync_id(n int DEFAULT 1) RETURNS bigint LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, public AS $f$
  INSERT INTO workspace_sync (workspace_id, last_sync_id) VALUES (current_setting('app.workspace_id')::uuid, n)
  ON CONFLICT (workspace_id) DO UPDATE SET last_sync_id = workspace_sync.last_sync_id + n, updated_at = now() RETURNING last_sync_id $f$;
CREATE TABLE outbox (id uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), workspace_id uuid, sync_id bigint, seq int NOT NULL, type text NOT NULL,
  entity_type text NOT NULL, entity_id uuid NOT NULL, ordering_key text NOT NULL, topics text[] NOT NULL, envelope jsonb NOT NULL, payload_ref text,
  idempotency_key text NOT NULL, relayed_at timestamptz, attempts smallint NOT NULL DEFAULT 0, PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, idempotency_key, created_at));
CREATE TABLE change_log (workspace_id uuid NOT NULL, sync_id bigint NOT NULL, seq int NOT NULL, entity_type text NOT NULL, entity_id uuid NOT NULL,
  action text NOT NULL CHECK (action IN ('create','update','remove','revoke')), scope jsonb NOT NULL, audience jsonb NOT NULL, channels text[] NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (workspace_id, sync_id, seq, created_at));
CREATE TABLE audit_log (id uuid NOT NULL DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, action text, level text, outcome text, target_type text, target_id uuid, metadata jsonb);
CREATE FUNCTION audit.write(p_action text, p_level text, p_outcome text, p_tt text, p_tid uuid, p_meta jsonb) RETURNS void LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, public AS $f$
  INSERT INTO audit_log (workspace_id, action, level, outcome, target_type, target_id, metadata) VALUES (current_setting('app.workspace_id')::uuid, p_action, p_level, p_outcome, p_tt, p_tid, p_meta) $f$;
ALTER TABLE outbox ENABLE ROW LEVEL SECURITY; ALTER TABLE outbox FORCE ROW LEVEL SECURITY;
ALTER TABLE change_log ENABLE ROW LEVEL SECURITY; ALTER TABLE change_log FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON outbox FOR INSERT WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY tenant ON change_log FOR INSERT WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_app;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT INSERT ON outbox, change_log TO draqen_app;`

func startPG(t *testing.T) (admin *pgx.Conn, appDSN string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u12-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		t.Skipf("cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Skip("no port mapping")
	}
	addr := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", addr)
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
	if _, err := admin.Exec(context.Background(), schemaSQL); err != nil {
		t.Fatal(err)
	}
	return admin, fmt.Sprintf(base, "draqen_app", "apppw")
}

func openDB(t *testing.T, dsn string) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: dsn, PoolMax: 64, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}
