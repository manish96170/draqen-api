//go:build dbtest

package migrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// writeFiles writes a tree to a temporary directory (the Lambda reads its migrations from disk).
func writeFiles(t *testing.T, m fstest.MapFS) string {
	t.Helper()
	dir := t.TempDir()
	for p, f := range m {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, f.Data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func pgBackend(t *testing.T, dsn string, dir string, wait time.Duration) Backend {
	t.Helper()
	return NewLambdaBackend(LambdaDeps{
		DSN: func(context.Context) (string, error) { return dsn, nil }, Dir: dir, Release: "1.0.0", LockWait: wait,
		open: func(ctx context.Context, dsn string) (store, func(), error) {
			c, err := Dial(ctx, dsn, time.Minute, 5*time.Second, "postgres")
			if err != nil {
				return nil, nil, err
			}
			return NewPgStore(c, nil), func() { _ = c.Close(context.Background()) }, nil
		}})
}

// Two concurrent `up` actions on one database serialise on the advisory lock of lock.go: every file is applied exactly once and neither run fails.
func TestAdvisoryLockSerialisesTwoConcurrentUpActionsOnPostgres(t *testing.T) {
	dsn := startPG(t)
	_, c := openStore(t, dsn)
	dir := writeTree(t)
	var wg sync.WaitGroup
	applied := make([]int, 2)
	errs := make([]error, 2)
	for i := range applied {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs, err := pgBackend(t, dsn, dir, 30*time.Second).Up(context.Background(), "", false)
			applied[i], errs[i] = len(recs), err
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || applied[0]+applied[1] != 4 {
		t.Fatalf("each file must be applied once across both runs: %v %v", applied, errs)
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations WHERE NOT dirty`); n != 4 {
		t.Fatalf("records %d", n)
	}
}

// While another session holds the lock, a second `up` waits its own deadline and answers migration_locked without applying anything.
func TestUpActionAnswersMigrationLockedWhileTheLockIsHeld(t *testing.T) {
	dsn := startPG(t)
	st, c := openStore(t, dsn)
	release, err := st.Lock(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = pgBackend(t, dsn, writeTree(t), 1500*time.Millisecond).Up(context.Background(), "", false)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Code != CodeLocked || !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("%v", err)
	}
	if time.Since(start) < time.Second {
		t.Fatalf("the run did not wait for the lock: %v", time.Since(start))
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'platform'`); n != 0 {
		t.Fatalf("something was created while the lock was held (%d tables)", n)
	}
	release()
	if recs, err := pgBackend(t, dsn, writeTree(t), time.Second).Up(context.Background(), "", false); err != nil || len(recs) != 4 {
		t.Fatalf("after release: %v %v", recs, err)
	}
}
