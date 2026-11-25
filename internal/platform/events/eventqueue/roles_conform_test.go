//go:build dbtest && rolesconform

package eventqueue_test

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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

// Conformance of the REAL roles migration (U58) to RelayContract: `go test -tags 'dbtest rolesconform' -run Conform ./internal/platform/events/eventqueue`.
// It bootstraps the cluster roles with deploy/sql/draqen_roles.sql, applies every platform migration as draqen_migrate, then runs CheckRoleContract
// as the real draqen_system and exercises the grants the relay and consumers need. It FAILS until the roles migration provides
// internal/platform/events/ROLES-GRANTS.md (no stand-in, no skip): an absent script or migration is a failure, not a skip.
func startConform(t *testing.T) (dsn func(user string) string) {
	t.Helper()
	if _, err := os.Stat("../../../../deploy/sql/draqen_roles.sql"); err != nil {
		t.Fatalf("the roles migration is not in this tree (deploy/sql/draqen_roles.sql missing): %v", err)
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	name, pw := "dq-f46b-"+hex.EncodeToString(b), hex.EncodeToString(b)+"x"
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw, "-c", "fsync=off")...).CombinedOutput(); err != nil {
		t.Fatalf("cannot start postgres: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	addr := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	dsn = func(u string) string { return fmt.Sprintf("postgres://%s:%s@%s/draqen?sslmode=disable", u, pw, addr) }
	ctx := context.Background()
	var su *pgx.Conn
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if su, err = pgx.Connect(ctx, strings.Replace(dsn("postgres"), "/draqen?", "/postgres?", 1)); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	defer su.Close(ctx)
	script, _ := os.ReadFile("../../../../deploy/sql/draqen_roles.sql")
	steps := []string{fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, pw), `CREATE DATABASE draqen OWNER draqen_migrate`, string(script)}
	for _, l := range []string{"draqen_app", "draqen_worker", "draqen_system"} {
		steps = append(steps, fmt.Sprintf(`ALTER ROLE %s PASSWORD '%s'`, l, pw))
	}
	steps = append(steps, `GRANT CONNECT ON DATABASE draqen TO draqen_app, draqen_worker, draqen_system`)
	for _, s := range steps {
		if _, err := su.Exec(ctx, s, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	}
	conn, err := migrate.Dial(ctx, dsn("draqen_migrate"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS("../../../../db/migrations"), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return dsn
}

func TestConformRolesMigrationMeetsRelayContract(t *testing.T) {
	dsn := startConform(t)
	sys, err := pgx.Connect(context.Background(), dsn("draqen_system"))
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Close(context.Background())
	if err := events.CheckRoleContract(context.Background(), sys); err != nil {
		t.Fatalf("the roles migration does not meet RelayContract:\n%s", strings.ReplaceAll(err.Error(), "; ", "\n"))
	}
}

// The relay raises system.outbox_lag_alert as the system role: an instance row (workspace_id NULL) must be insertable and nothing else.
func TestConformSystemRoleInsertsOnlyTheInstanceAlert(t *testing.T) {
	dsn := startConform(t)
	sys, err := pgx.Connect(context.Background(), dsn("draqen_system"))
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Close(context.Background())
	ins := `INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 VALUES (gen_random_uuid(), now(), %s, 0, 'system.outbox_lag_alert', 'system', gen_random_uuid(), 'none:x', '{}', '{}', gen_random_uuid()::text)`
	if _, err := sys.Exec(context.Background(), fmt.Sprintf(ins, "NULL")); err != nil {
		t.Fatalf("instance alert insert refused: %v", err)
	}
	var pe *pgconn.PgError
	if _, err := sys.Exec(context.Background(), fmt.Sprintf(ins, "gen_random_uuid()")); !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("a tenant row insert by the system role must be refused (42501): %v", err)
	}
}
