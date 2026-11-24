//go:build dbtest

package idempotency_test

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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// standIn is the test-only stand-in for the tenant roles and app.set_context (the real ones are U58 and F27-I02, not merged) and the
// effects table of the fence tests. idempotency_keys is NOT created here: the real platform migrations (U81, db/migrations/platform) are applied
// first, so these tests run against the production table, its RLS and its policy.
const standIn = `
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
CREATE TABLE effects (workspace_id uuid NOT NULL, chunk int NOT NULL, who text NOT NULL);
ALTER TABLE effects ENABLE ROW LEVEL SECURITY; ALTER TABLE effects FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON effects USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON effects, idempotency_keys TO draqen_app;`

// migrateReal applies every migration of db/migrations with the U06 runner as a test-only draqen_migrate (the runner refuses any other identity).
func migrateReal(t *testing.T, admin *pgx.Conn, base string) {
	t.Helper()
	ctx := context.Background()
	if _, err := admin.Exec(ctx, "CREATE ROLE draqen_migrate LOGIN PASSWORD 'migpw' SUPERUSER"); err != nil {
		t.Fatal(err)
	}
	conn, err := migrate.Dial(ctx, fmt.Sprintf(base, "draqen_migrate", "migpw"), time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS("../../../db/migrations"), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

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
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u17-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--label", "draqen-testkit-pkg=1", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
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
			dockerreq.Unavailable(t, "postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	migrateReal(t, admin, base)
	if _, err := admin.Exec(context.Background(), standIn); err != nil {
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
