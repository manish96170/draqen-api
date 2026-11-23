//go:build dbtest

package migrate

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func realSchema(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000000_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func platformTree(t *testing.T, extra map[string]string) fstest.MapFS {
	m := tree(extra)
	m["platform/20260101000000_s.sql"] = &fstest.MapFile{Data: []byte(realSchema(t))}
	return m
}

func TestNoTxDirtyAndRepairOnPostgres(t *testing.T) {
	st, c := openStore(t, startPG(t))
	hdr := "-- +module: issues\n-- +phase: expand\n-- +notx\n-- +goose Up\n"
	tr := platformTree(t, map[string]string{
		"issues/20260301000000_t.sql": up("issues", "expand", ""),
		"issues/20260302000000_i.sql": hdr + "CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS i1 ON issues_t (id);\nCREATE INDEX CONCURRENTLY IF NOT EXISTS i2 ON issues_t (id);\n",
	})
	r, _ := New(st, tr, Options{Release: "1.0.0"})
	if _, err := r.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE dirty`); n != 0 {
		t.Fatal("dirty must be cleared after success")
	}
	tr["issues/20260303000000_bad.sql"] = &fstest.MapFile{Data: []byte(hdr + "CREATE INDEX CONCURRENTLY IF NOT EXISTS i3 ON issues_t (id);\nCREATE INDEX CONCURRENTLY nope ON missing_table (id);\n")}
	r, _ = New(st, tr, Options{Release: "1.0.0"})
	var se *StepError
	if _, err := r.Up(context.Background()); !errors.As(err, &se) || se.Code != "42P01" {
		t.Fatalf("%v", err)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE dirty`); n != 1 {
		t.Fatal("a failed notx file must stay dirty")
	}
	if _, err := r.Up(context.Background()); !errors.Is(err, ErrDirty) {
		t.Fatalf("dirty must block: %v", err)
	}
	if fixed, err := r.Repair(context.Background()); err != nil || len(fixed) != 1 {
		t.Fatalf("%v %v", fixed, err)
	}
	tr["issues/20260303000000_bad.sql"].Data = []byte(hdr + "CREATE INDEX CONCURRENTLY IF NOT EXISTS i3 ON issues_t (id);\n")
	r, _ = New(st, tr, Options{Release: "1.0.0"})
	if done, err := r.Up(context.Background()); err != nil || len(done) != 1 {
		t.Fatalf("%v %v", done, err)
	}
}

func TestSecondRunnerWaitsOnAdvisoryLockAndTimesOut(t *testing.T) {
	dsn := startPG(t)
	a, _ := openStore(t, dsn)
	b, _ := openStore(t, dsn)
	rel, err := a.Lock(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Lock(context.Background(), 600*time.Millisecond); !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("%v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	var got error
	go func() {
		defer wg.Done()
		var rb func()
		if rb, got = b.Lock(context.Background(), 10*time.Second); got == nil {
			rb()
		}
	}()
	time.Sleep(500 * time.Millisecond)
	rel()
	wg.Wait()
	if got != nil {
		t.Fatalf("the waiter must get the lock once it is released: %v", got)
	}
}

func TestContractGateAndRoleRefusalOnPostgres(t *testing.T) {
	dsn := startPG(t)
	st, c := openStore(t, dsn)
	files := map[string]string{
		"issues/20260301000000_t.sql":          up("issues", "expand", ""),
		"issues/20260401000000_d.contract.sql": "-- +module: issues\n-- +phase: contract\n-- +depends: issues@20260301000000\n-- +goose Up\nDROP TABLE issues_t;\n",
	}
	r, _ := New(st, platformTree(t, files), Options{Release: "1.0.0"})
	if _, err := r.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, _ = New(st, platformTree(t, files), Options{Release: "1.2.0", Contract: true})
	if _, err := r.Up(context.Background()); !errors.Is(err, ErrGate) {
		t.Fatalf("no release row: %v", err)
	}
	_, _ = c.Exec(context.Background(), `INSERT INTO platform.app_releases VALUES ('1.2.0', now(), 'abc', '1.0.0')`)
	if _, err := r.Up(context.Background()); !errors.Is(err, ErrGate) {
		t.Fatalf("min_compatible equals the expand release: %v", err)
	}
	_, _ = c.Exec(context.Background(), `UPDATE platform.app_releases SET min_compatible_release = '1.1.0'`)
	if done, err := r.Up(context.Background()); err != nil || len(done) != 1 {
		t.Fatalf("%v %v", done, err)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issues_t'`); n != 0 {
		t.Fatal("contract file did not run")
	}
	_, _ = c.Exec(context.Background(), `CREATE ROLE draqen_app LOGIN PASSWORD 'pw' NOSUPERUSER`)
	if _, err := Dial(context.Background(), "postgres://draqen_app:pw@"+c.Config().Host+":"+itoa(int64(c.Config().Port))+"/postgres?sslmode=disable", time.Minute, time.Second); !errors.Is(err, ErrRole) {
		t.Fatalf("a request role must be refused: %v", err)
	}
}
