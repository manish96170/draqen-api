//go:build dbtest

package events

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// Optional integration suite: `go test -tags dbtest ./internal/platform/events`. It needs docker and postgres:16-alpine and skips otherwise.
// The tables, RLS, ops.next_sync_id and audit.write come from the real platform migration (db/migrations/platform, U80), applied statement by
// statement through migrate.Load. Only what no merged migration provides is a stand-in: the roles (roles migration, DEC-1), app.set_context
// and the ws/members tables its callers read (01 identity). Grants are the roles migration's job and are repeated here for draqen_app only.
const prelude = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE SCHEMA app;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
          set_config('app.member_type', p_mt, true), set_config('app.actor_type', p_at, true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;`

const grants = `
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_app;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT INSERT ON outbox, change_log TO draqen_app;`

// loadSchema applies prelude, the real migration files of the platform module in version order, then grants.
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

func startPG(t *testing.T) (admin *pgx.Conn, appDSN string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u12-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--label", "draqen-testkit-pkg=1", "--name", name, "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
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
			dockerreq.Unavailable(t, "postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	if err := loadSchema(context.Background(), admin); err != nil {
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
