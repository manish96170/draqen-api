//go:build dbtest

package migrate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Needs docker and postgres:16-alpine (`go test -tags dbtest ./internal/platform/migrate`); skips otherwise.
func startPG(t *testing.T) (dsn string) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := containerPrefix()+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw)...).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
	}
	dsn = fmt.Sprintf("postgres://postgres:%s@%s/postgres?sslmode=disable", pw, strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		c, err := pgx.Connect(context.Background(), dsn)
		if err == nil {
			_, err = c.Exec(context.Background(), "SELECT 1")
			_ = c.Close(context.Background())
		}
		if err == nil {
			return dsn
		}
		if time.Now().After(deadline) {
			dockerreq.Unavailable(t, "postgres not ready: %v", err)
		}
	}
}

// containerPrefix is DRAQEN_TEST_CONTAINER_PREFIX when set (a shared machine gives each session its own), else dq-u06-.
func containerPrefix() string {
	if p := os.Getenv("DRAQEN_TEST_CONTAINER_PREFIX"); p != "" {
		return p
	}
	return "dq-u06-"
}

func openStore(t *testing.T, dsn string) (*PgStore, *pgx.Conn) {
	t.Helper()
	c, err := Dial(context.Background(), dsn, time.Minute, 5*time.Second, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return NewPgStore(c, nil), c
}

func count(t *testing.T, c *pgx.Conn, q string) (n int) {
	t.Helper()
	if err := c.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEmptyToHeadIdempotentAndTamper(t *testing.T) {
	dsn := startPG(t)
	st, c := openStore(t, dsn)
	tr := baseTree()
	tr["platform/20260101000000_s.sql"].Data = []byte(realSchema(t))
	r, err := New(st, tr, Options{Release: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	done, err := r.Up(context.Background())
	if err != nil || len(done) != 4 {
		t.Fatalf("%v %v", done, err)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE NOT dirty`); n != 4 {
		t.Fatalf("records %d", n)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'platform' AND table_name = 'app_releases'`); n != 1 {
		t.Fatal("app_releases missing")
	}
	if again, err := r.Up(context.Background()); err != nil || len(again) != 0 {
		t.Fatalf("%v %v", again, err)
	}
	tr["issues/20260301000000_a.sql"].Data = append(tr["issues/20260301000000_a.sql"].Data, "-- edit\n"...)
	r2, _ := New(st, tr, Options{Release: "1.1.0"})
	if _, err := r2.Up(context.Background()); err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("tamper must abort: %v", err)
	}
}
