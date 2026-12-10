//go:build dbtest

package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// The two-step claim against the real roles and platform migrations (U58): the claim runs as draqen_system and cannot read the payload, the
// work runs as draqen_app under RLS in another transaction, and SET LOCAL ROLE from the system login is refused by the role contract.
func startRoles(t *testing.T) (admin *pgx.Conn, app, sys string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
		return nil, "", ""
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u60-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw, "-c", "fsync=off")...).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
		return nil, "", ""
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
		return nil, "", ""
	}
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if admin, err = pgx.Connect(context.Background(), fmt.Sprintf(base, "postgres", pw)); err == nil {
			if _, err = admin.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			dockerreq.Unavailable(t, "postgres did not become ready: %v", err)
			return nil, "", ""
		}
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	loadRoles(t, admin)
	return admin, fmt.Sprintf(base, "draqen_app", "apppw"), fmt.Sprintf(base, "draqen_system", "syspw")
}

func loadRoles(t *testing.T, admin *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	roles, err := os.ReadFile("../../../deploy/sql/draqen_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, string(roles)+"\nALTER ROLE draqen_app PASSWORD 'apppw'; ALTER ROLE draqen_system PASSWORD 'syspw';"); err != nil {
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
	if _, err := admin.Exec(ctx, `INSERT INTO job_kinds (key, queue, owner_domain, max_attempts, timeout_s, description, event_kind)
	 VALUES ('test.noop', 'jobs-bulk', '06', 5, 60, 't', NULL) ON CONFLICT (key) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
}

type claimed struct{ id, ws uuid.UUID }

func sqlState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

func openPools(t *testing.T, app, sys string) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: app, SystemDSN: sys, PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func seedJob(t *testing.T, admin *pgx.Conn, ws uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := admin.Exec(context.Background(), `INSERT INTO jobs (id, workspace_id, queue, kind, run_at, payload) VALUES ($1, $2, 'jobs-bulk', 'test.noop', now() - interval '1 minute', '{"k": "v"}')`, id, ws); err != nil {
		t.Fatal(err)
	}
	return id
}

func takeJob(role *string, id uuid.UUID) func(context.Context, db.Tx) (claimed, bool, error) {
	return func(ctx context.Context, tx db.Tx) (c claimed, ok bool, err error) {
		if err = tx.QueryRow(ctx, `SELECT current_user::text`).Scan(role); err != nil {
			return c, false, err
		}
		err = tx.QueryRow(ctx, `UPDATE jobs SET state = 'running', attempts = attempts + 1 WHERE id = $1 AND state = 'queued' RETURNING id, workspace_id`, id).Scan(&c.id, &c.ws)
		return c, err == nil, err
	}
}
