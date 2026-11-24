//go:build dbtest

package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Optional integration suite: `go test -tags dbtest ./internal/platform/db`. It needs docker and the postgres:16-alpine image; it skips
// otherwise. The schema below is a stand-in for the F00/01 migrations (U06): same GUC names, same nullif policy form, same set_context shape.
const schemaSQL = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE SCHEMA app;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
CREATE TABLE items (workspace_id uuid NOT NULL, v int NOT NULL);
ALTER TABLE items ENABLE ROW LEVEL SECURITY; ALTER TABLE items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)
  WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
          set_config('app.member_type', p_mt, true), set_config('app.actor_type', p_at, true),
          set_config('app.view_as_session_id', coalesce(p_view::text, ''), true), set_config('app.is_admin', CASE WHEN p_admin THEN '1' ELSE '' END, true);
  RETURN QUERY SELECT (SELECT w.roles_epoch FROM public.ws w WHERE w.id = p_ws), (SELECT m.authz_epoch FROM public.members m WHERE m.ws = p_ws AND m.uid = p_user);
END $f$;
GRANT USAGE ON SCHEMA app TO draqen_app; GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app;
GRANT SELECT ON ws, members TO draqen_app; GRANT SELECT, INSERT ON items TO draqen_app;`

func startPG(t *testing.T) (admin *pgx.Conn, dsn string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u05-"+hex.EncodeToString(b), hex.EncodeToString(b)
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
	deadline := time.Now().Add(40 * time.Second)
	for {
		admin, err = pgx.Connect(context.Background(), fmt.Sprintf(base, "postgres", pw))
		if err == nil {
			if _, err = admin.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			dockerreq.Unavailable(t, "postgres did not become ready (sqlstate %q)", sqlState(err))
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	if _, err := admin.Exec(context.Background(), schemaSQL); err != nil {
		t.Fatal(err)
	}
	return admin, fmt.Sprintf(base, "draqen_app", "apppw")
}

func openPG(t *testing.T, dsn string, execMode pgx.QueryExecMode) DB {
	t.Helper()
	c, err := normalize(Config{Mode: ModePG, Profile: ProfileTest, AppDSN: dsn, PoolMax: 1, ConnectTimeout: 5 * time.Second, WakeRetries: 1})
	if err != nil {
		t.Fatal(err)
	}
	pc, err := buildPoolConfig(c, dsn, RoleApp)
	if err != nil {
		t.Fatal(err)
	}
	pc.ConnConfig.DefaultQueryExecMode = execMode
	d := &impl{cfg: c, clk: clock.System(), limits: limitsFor(c.Profile, c.StmtTimeout), rnd: func() float64 { return 0 }, primary: &lazyPool{cfg: pc}}
	t.Cleanup(d.Close)
	return d
}
