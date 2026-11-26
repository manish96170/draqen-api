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
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// Integration suite: `go test -tags dbtest ./internal/platform/queue`. It needs docker and postgres:16-alpine and skips otherwise.
// The tables come from the real platform migrations (db/migrations/platform: U06, U80, U07, U81, applied through migrate.Load); the suite
// SKIPS, with the reason, when the U81 file is absent. Only what no merged migration provides is a stand-in, declared here: the roles
// job kind fixtures; roles, grants, policies and app.set_context are the real ones (U58). No platform table is created by hand.
const grants = `
INSERT INTO job_kinds (key, queue, owner_domain, max_attempts, timeout_s, description, event_kind) VALUES
 ('test.noop', 'jobs-bulk', '06', 5, 60, 't', NULL), ('test.loud', 'jobs-bulk', '06', 3, 60, 't', 'bulk_batch'),
 ('test.two', 'jobs-bulk', '06', 2, 60, 't', NULL), ('rules.run', 'jobs-bulk', '06', 5, 60, 't', NULL), ('test.off', 'jobs-bulk', '06', 5, 60, 't', NULL)
 ON CONFLICT (key) DO NOTHING;
UPDATE job_kinds SET enabled = false WHERE key = 'test.off';`

func loadSchema(ctx context.Context, admin *pgx.Conn) error {
	roles, err := os.ReadFile("../../../deploy/sql/draqen_roles.sql")
	if err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, string(roles)+"\nALTER ROLE draqen_app PASSWORD 'apppw'; ALTER ROLE draqen_system PASSWORD 'syspw';"); err != nil {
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
		dockerreq.Unavailable(t, "docker not available")
		return nil, "", ""
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u14f2-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw, "-c", "fsync=off", "-c", "max_connections=300")...).CombinedOutput(); err != nil {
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
