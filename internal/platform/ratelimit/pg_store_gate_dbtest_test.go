//go:build dbtest

package ratelimit_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// U97-07: the contract file runs through the real runner and its release gate, on a database built by the same runner: first the expand files
// (the policy is still there), then, once a release with a higher min_compatible_release exists, the contract file (the policy is gone).
func TestContractMigrationThroughTheRunnerAndGate(t *testing.T) {
	cl.once.Do(start)
	if cl.err != nil {
		dockerreq.Unavailable(t, "%v", cl.err)
	}
	ctx := context.Background()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "g" + hex.EncodeToString(b)
	root, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close(ctx)
	if _, err = root.Exec(ctx, "CREATE DATABASE "+name+" OWNER draqen_migrate"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	c, err := pgx.Connect(ctx, cl.dsn("draqen_migrate", cl.pw, name))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	run := func(release string, contract bool) error {
		r, err := migrate.New(migrate.NewPgStore(c, nil), os.DirFS("../../../db/migrations"), migrate.Options{Release: release, Contract: contract})
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.Up(ctx)
		return err
	}
	policies := func() (n int) {
		if err := c.QueryRow(ctx, `SELECT count(*) FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname = 'system_buckets'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := run("0.0.1", false); err != nil || policies() != 1 {
		t.Fatalf("expand only: %v, policies %d, want 1", err, policies())
	}
	if err := run("0.0.2", true); !errors.Is(err, migrate.ErrGate) || policies() != 1 {
		t.Fatalf("no release row: %v, policies %d", err, policies())
	}
	if _, err := c.Exec(ctx, `INSERT INTO platform.app_releases (release, git_sha, min_compatible_release) VALUES ('0.0.2', 'x', '0.0.2')`); err != nil {
		t.Fatal(err)
	}
	recorded := func() (n int) {
		if err := c.QueryRow(ctx, `SELECT count(*) FROM platform.schema_migrations WHERE module = 'platform' AND version = 20260101000640 AND phase = 'contract' AND NOT dirty`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if recorded() != 0 {
		t.Fatal("the contract file is recorded before it ran")
	}
	if err := run("0.0.2", true); err != nil || policies() != 0 || recorded() != 1 {
		t.Fatalf("contract: %v, policies %d, recorded %d, want 0 and 1 (the security suite reads this row)", err, policies(), recorded())
	}
}
