//go:build dbtest

package idempotency_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// ddl is the idempotency_keys DDL of data-model 06 9.4 plus a stand-in for the tenant roles and app.set_context (the real ones are U58 and
// F27-I02, not merged). db/ddl/ does not exist in the repository, so the DDL lives here; U81 (platform runtime tables, proposal) will own it.
const ddl = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE SCHEMA app;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
GRANT SELECT ON ws, members TO draqen_app;
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true);
  RETURN QUERY SELECT (SELECT w.roles_epoch FROM public.ws w WHERE w.id = p_ws), (SELECT m.authz_epoch FROM public.members m WHERE m.ws = p_ws AND m.uid = p_user);
END $f$;
GRANT USAGE ON SCHEMA app TO draqen_app; GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app;
CREATE TABLE idempotency_keys (
  workspace_id uuid NOT NULL, credential_ref text NOT NULL, scope text NOT NULL, key text NOT NULL, request_hash bytea NOT NULL, actor_id uuid,
  state text NOT NULL DEFAULT 'in_progress' CHECK (state IN ('in_progress','completed')), claimed_until timestamptz, generation bigint NOT NULL DEFAULT 1, applied boolean NOT NULL DEFAULT false,
  response_status smallint, resource_ref uuid, last_sync_id bigint, change_group_id uuid, etag text, chunk_results jsonb, response_body jsonb, response_headers jsonb,
  response_withheld boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  PRIMARY KEY (workspace_id, credential_ref, scope, key));
CREATE INDEX ON idempotency_keys (expires_at);
CREATE TABLE effects (workspace_id uuid NOT NULL, chunk int NOT NULL, who text NOT NULL);
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['idempotency_keys', 'effects'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
  EXECUTE format($p$CREATE POLICY tenant ON %I USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)$p$, t);
  EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO draqen_app', t);
END LOOP; END $$;`

type pgEnv struct {
	admin *pgx.Conn
	db    db.DB
	clk   clock.Clock
	fake  *clock.FakeClock
	store idempotency.Store
	ws    uuid.UUID
}

func startPG(t *testing.T, lease time.Duration) *pgEnv {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u17-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		t.Skipf("cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Skip("no port mapping")
	}
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	var admin *pgx.Conn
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
	if _, err := admin.Exec(context.Background(), ddl); err != nil {
		t.Fatal(err)
	}
	fake := clock.Fake(time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC))
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: fmt.Sprintf(base, "draqen_app", "apppw"), PoolMax: 8,
		ConnectTimeout: 5 * time.Second, WakeRetries: 1}, fake)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return &pgEnv{admin: admin, db: d, clk: fake, fake: fake, store: idempotency.NewPostgres(d, fake, idempotency.Options{Lease: lease}), ws: uuid.New()}
}
