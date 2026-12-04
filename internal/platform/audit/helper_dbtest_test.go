//go:build dbtest

package audit_test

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// One throwaway Postgres (container prefix dq-u64-, testkit label, --rm) holds the real roles script and every platform migration. Every test works
// in its own workspace ids, so chains never meet; a test that needs the whole-database Run starts its own container.

type env struct {
	admin, app *pgxpool.Pool // admin is the container superuser (the attacker with owner access); app is draqen_app
	sysDSN     string
	name       string
}

var shared *env

func TestMain(m *testing.M) {
	code := m.Run()
	if shared != nil {
		_ = exec.Command("docker", "rm", "-fv", shared.name).Run()
	}
	os.Exit(code)
}

func start(t testing.TB) *env {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u64-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw, "-c", "fsync=off", "-c", "max_connections=200")...).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	e := &env{name: name}
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal("no port mapping")
	}
	base := fmt.Sprintf("postgres://%%s:%%s@%s/postgres?sslmode=disable", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	ctx := context.Background()
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if e.admin, err = pgxpool.New(ctx, fmt.Sprintf(base, "postgres", pw)); err == nil {
			if _, err = e.admin.Exec(ctx, "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("postgres did not become ready: %v", err)
		}
	}
	roles, err := os.ReadFile("../../../deploy/sql/draqen_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.admin.Exec(ctx, string(roles)+"\nALTER ROLE draqen_app PASSWORD 'apppw'; ALTER ROLE draqen_system PASSWORD 'syspw';"); err != nil {
		t.Fatal(err)
	}
	_, files, err := migrate.Load(os.DirFS("../../../db/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		for _, stmt := range f.Up {
			if f.Module == "platform" {
				if _, err := e.admin.Exec(ctx, stmt); err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
	}
	e.sysDSN = fmt.Sprintf(base, "draqen_system", "syspw")
	if e.app, err = pgxpool.New(ctx, fmt.Sprintf(base, "draqen_app", "apppw")); err != nil {
		t.Fatal(err)
	}
	return e
}

func sharedEnv(t testing.TB) *env {
	if shared == nil {
		shared = start(t)
	}
	return shared
}

func (e *env) openDB(t testing.TB) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileScheduler, AppDSN: strings.Replace(e.sysDSN, "draqen_system:syspw", "draqen_app:apppw", 1),
		SystemDSN: e.sysDSN, PoolMax: 20, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// seed writes n audit rows into ws through the real audit.write as draqen_app, perTx rows per transaction.
func (e *env) seed(t testing.TB, ws uuid.UUID, n, perTx int) {
	t.Helper()
	ctx := context.Background()
	for done := 0; done < n; {
		tx, err := e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < perTx && done < n; i, done = i+1, done+1 {
			if _, err := tx.Exec(ctx, `SELECT audit.write($1, 'log', 'success', 'issue', $2, '{"v":1,"via":"api"}')`, fmt.Sprintf("test.action_%d", done), uuid.New()); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) sealer(t testing.TB, batch int, clk clock.Clock) *audit.Sealer {
	t.Helper()
	s, err := audit.NewSealer(e.openDB(t), audit.Config{BatchSize: batch, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *env) count(t testing.TB, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := e.admin.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cleanup removes only this env's container, by its dq-u64- name (never an id list or a prune).
func (e *env) cleanup() error { return exec.Command("docker", "rm", "-fv", e.name).Run() }
