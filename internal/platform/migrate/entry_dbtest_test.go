//go:build dbtest

package migrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func pgParams(t *testing.T, dsn string) UpParams {
	t.Helper()
	return UpParams{DSN: dsn, Dir: writeTree(t), Release: "1.0.0", LockWait: time.Second,
		open: func(ctx context.Context, dsn string) (store, func(), error) {
			c, err := Dial(ctx, dsn, time.Minute, 5*time.Second, "postgres")
			if err != nil {
				return nil, nil, err
			}
			return NewPgStore(c, nil), func() { _ = c.Close(context.Background()) }, nil
		}}
}

func TestUpOnPostgresAppliesAndIsIdempotent(t *testing.T) {
	dsn := startPG(t)
	_, c := openStore(t, dsn)
	p := pgParams(t, dsn)
	if recs, err := Up(context.Background(), p); err != nil || len(recs) != 4 {
		t.Fatalf("%v %v", recs, err)
	}
	if recs, err := Up(context.Background(), p); err != nil || len(recs) != 0 {
		t.Fatalf("second run %v %v", recs, err)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE NOT dirty`); n != 4 {
		t.Fatalf("records %d", n)
	}
}

func TestUpOnPostgresWaitsForTheLockAndTimesOut(t *testing.T) {
	dsn := startPG(t)
	st, _ := openStore(t, dsn)
	release, err := st.Lock(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p := pgParams(t, dsn)
	if _, err := Up(context.Background(), p); !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("held lock: %v", err)
	}
	release()
	if recs, err := Up(context.Background(), p); err != nil || len(recs) != 4 {
		t.Fatalf("after release: %v %v", recs, err)
	}
}

func TestUpOnPostgresRefusesAnEditedFileAndAppliesNothingMore(t *testing.T) {
	dsn := startPG(t)
	_, c := openStore(t, dsn)
	p := pgParams(t, dsn)
	if _, err := Up(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(p.Dir, "issues", "20260301000000_a.sql")
	b, _ := os.ReadFile(f)
	if err := os.WriteFile(f, append(b, "-- edit\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(p.Dir, "ident", "20260901000000_b.sql")
	if err := os.WriteFile(extra, []byte(up("ident", "expand", "")), 0o600); err != nil {
		t.Fatal(err)
	}
	var ce *ChecksumError
	if _, err := Up(context.Background(), p); !errors.As(err, &ce) {
		t.Fatalf("want ChecksumError: %v", err)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations`); n != 4 {
		t.Fatalf("records %d", n)
	}
}

func TestUpOnPostgresFailedFileLeavesNoPartialState(t *testing.T) {
	dsn := startPG(t)
	_, c := openStore(t, dsn)
	p := pgParams(t, dsn)
	bad := "-- +module: issues\n-- +phase: expand\n-- +goose Up\nCREATE TABLE half_done (id int);\nINSERT INTO no_such_table VALUES (1);\n"
	if err := os.WriteFile(filepath.Join(p.Dir, "issues", "20260401000000_bad.sql"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, err := Up(context.Background(), p)
	var se *StepError
	if !errors.As(err, &se) || len(recs) != 4 {
		t.Fatalf("%v %v", recs, err)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'half_done'`); n != 0 {
		t.Fatal("a failed file left a table behind")
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE version = 20260401000000 OR dirty`); n != 0 {
		t.Fatal("a failed file left a record")
	}
}
