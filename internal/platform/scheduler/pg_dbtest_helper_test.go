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
// Everything below the container is real: deploy/sql/draqen_roles.sql, every platform migration (U58 roles, grants and policies included).
// No role, grant, policy or app.set_context is a stand-in.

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
