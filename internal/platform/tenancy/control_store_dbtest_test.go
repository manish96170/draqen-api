//go:build dbtest

package tenancy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// controlDDL is the column subset of 06d section 30.3 and 30.4 that the store reads (types and defaults as documented).
const controlDDL = `
CREATE EXTENSION IF NOT EXISTS citext;
CREATE SCHEMA control;
CREATE TABLE control.tenant_placements (workspace_id uuid PRIMARY KEY, slug citext NOT NULL, database_ref text NOT NULL, tier text NOT NULL DEFAULT 'pooled',
 schema_name text, db_role_name text, region text NOT NULL, epoch bigint NOT NULL DEFAULT 1, status text NOT NULL DEFAULT 'provisioning', ring text NOT NULL DEFAULT 'standard',
 lane text NOT NULL DEFAULT 'standard', kms_mode text NOT NULL DEFAULT 'shared_kek', kms_key_ref text, s3_bucket text, s3_prefix text NOT NULL,
 s3_scope text NOT NULL DEFAULT 'prefix_check', schema_epoch bigint NOT NULL DEFAULT 0, migration_state text NOT NULL DEFAULT 'current',
 updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz);
CREATE TABLE control.tenant_limits (workspace_id uuid PRIMARY KEY REFERENCES control.tenant_placements, rate_rps int NOT NULL DEFAULT 50, rate_burst int NOT NULL DEFAULT 200,
 max_concurrency int NOT NULL DEFAULT 10, strict_concurrency boolean NOT NULL DEFAULT false, jobs_max_running int NOT NULL DEFAULT 4, jobs_per_minute int NOT NULL DEFAULT 300,
 queue_weight int NOT NULL DEFAULT 1, max_upload_bytes bigint, max_db_bytes_soft bigint, max_db_bytes_hard bigint, max_storage_bytes bigint, kill_switches jsonb NOT NULL DEFAULT '{}');`

func startControlPG(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		dockerreq.Unavailable(t, "docker not available")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u43-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw)...).CombinedOutput(); err != nil {
		dockerreq.Unavailable(t, "cannot start postgres container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		dockerreq.Unavailable(t, "no port mapping")
	}
	dsn := fmt.Sprintf("postgres://postgres:%s@%s/postgres?sslmode=disable", pw, strings.TrimSpace(strings.Split(string(out), "\n")[0]))
	var pool *pgxpool.Pool
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if pool, err = pgxpool.New(context.Background(), dsn); err == nil {
			if _, err = pool.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			dockerreq.Unavailable(t, "postgres did not become ready: %v", err)
		}
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(context.Background(), controlDDL, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestSQLControlStoreAgainstControlSchema(t *testing.T) {
	pool := startControlPG(t)
	s, err := NewSQLControlStore(pool)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	ins := func(id uuid.UUID, slug, ref, status, ring string, del bool) {
		q := `INSERT INTO control.tenant_placements (workspace_id, slug, database_ref, region, status, ring, s3_prefix, deleted_at)
		 VALUES ($1,$2::citext,$3,'us-east-2',$4,$5,'t/'||$2::text||'/', CASE WHEN $6 THEN now() END)`
		if _, err := pool.Exec(context.Background(), q, id, slug, ref, status, ring, del); err != nil {
			t.Fatal(err)
		}
	}
	ins(a, "acme", "primary", "active", "early", false)
	ins(b, "beta", "silo-b", "moving", "standard", false)
	ins(c, "gone", "primary", "active", "standard", true)
	if _, err := pool.Exec(context.Background(), `INSERT INTO control.tenant_limits (workspace_id, rate_rps, kill_switches, max_storage_bytes) VALUES ($1, 77, '{"ai": true}', 1000)`, a); err != nil {
		t.Fatal(err)
	}
	got, err := s.BySlug(context.Background(), "ACME")
	if err != nil || got.WorkspaceID != a || got.Limits.RPS != 77 || !got.Limits.KillSwitches["ai"] || got.Limits.MaxStorageBytes != 1000 || got.Status != StatusActive || got.Ring != "early" {
		t.Fatalf("%+v %v", got, err)
	}
	if p, err := s.ByID(context.Background(), b); err != nil || p.Limits.RPS != 0 || p.DatabaseRef != "silo-b" || p.Limits.KillSwitches == nil {
		t.Fatalf("a placement without a limits row still loads: %+v %v", p, err)
	}
	if _, err := s.ByID(context.Background(), c); !errors.Is(err, ErrUnknownTenant) {
		t.Fatal("soft-deleted rows are unknown", err)
	}
	if l, err := s.Limits(context.Background(), a); err != nil || l.RPS != 77 {
		t.Fatal(l, err)
	}
	all, _ := s.List(context.Background(), ListFilter{})
	early, _ := s.List(context.Background(), ListFilter{Ring: []string{"early"}})
	silo, _ := s.List(context.Background(), ListFilter{DatabaseRef: "silo-b", Status: []Status{StatusMoving}})
	none, _ := s.List(context.Background(), ListFilter{ActiveSince: time.Now().Add(time.Hour)})
	if len(all) != 2 || all[0].Slug != "acme" || len(early) != 1 || len(silo) != 1 || silo[0].WorkspaceID != b || len(none) != 0 {
		t.Fatal(len(all), len(early), len(silo), len(none))
	}
}
