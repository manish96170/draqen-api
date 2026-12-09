package migrate

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// DefaultDir is the migrations root of every entrypoint (the image carries it next to the binary).
const DefaultDir = "db/migrations"

// UpParams is one `migrate up` run. It is the only way an entrypoint applies migrations: `dq migrate up`, the Lambda custom-resource profile
// and MIGRATE_ON_BOOT all end in Up, so the lock, order, checksum, gate and rollback rules live in one place (F00-U117).
type UpParams struct {
	DSN      string        // the direct draqen_migrate DSN
	Dir      string        // empty means DefaultDir
	Release  string        // MAJOR.MINOR.PATCH recorded with each applied file
	LockWait time.Duration // zero means DefaultLockWait
	Contract bool          // also run contract files, each behind its gate; the boot and deploy entrypoints leave it false
	Clock    clock.Clock   // the partition step's clock; nil means the system clock
	Budget   time.Duration // the partition step's time budget; zero means DefaultPartitionBudget
	Roles    *RolesParams  // when set, the roles bootstrap runs first, on its own connection (F27-I02)
	open     func(ctx context.Context, dsn string) (store, func(), error)
}

// ErrNoDSN: the migration DSN is empty.
var ErrNoDSN = errors.New("migrate: DB_MIGRATE_DSN is required (the direct draqen_migrate DSN)")

// ReleaseFromEnv is the release a run records: APP_RELEASE, else RELEASE.
func ReleaseFromEnv(getenv func(string) string) string {
	if v := getenv("APP_RELEASE"); v != "" {
		return v
	}
	return getenv("RELEASE")
}

// Up applies the pending migrations of p, then extends the partitions of every registered table to its horizon on the same owner connection (the partition
// step: it needs the table owner, and it fails the run when it fails, so a deploy never starts the app on a table about to run out of partitions). It returns what it applied. Nothing is applied when the DSN, release or files are invalid, when
// the advisory lock is not won, or when a checksum or contract gate refuses; a file that fails rolls back and leaves the schema as it was.
func Up(ctx context.Context, p UpParams) ([]Record, error) {
	if p.DSN == "" {
		return nil, ErrNoDSN
	}
	if p.Dir == "" {
		p.Dir = DefaultDir
	}
	if p.Roles != nil {
		if err := Roles(ctx, *p.Roles); err != nil {
			return nil, err
		}
	}
	open := p.open
	if open == nil {
		open = openPg
	}
	st, closeFn, err := open(ctx, p.DSN)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	r, err := New(st, os.DirFS(p.Dir), Options{Release: p.Release, Contract: p.Contract, LockWait: p.LockWait})
	if err != nil {
		return nil, err
	}
	recs, err := r.Up(ctx)
	if err != nil {
		return recs, err
	}
	_, err = coverPartitions(ctx, st, p.Clock, p.Budget)
	return recs, err
}

// Reason is the text of err that is safe to log: the typed errors of this package (SQLSTATE only, file names, checksums) keep their text and
// anything else is withheld.
func Reason(err error) string {
	var ce *ChecksumError
	var se *StepError
	var pe *PartitionError
	var re *RolesError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ce), errors.As(err, &se), errors.As(err, &pe), errors.As(err, &re):
		return err.Error()
	}
	for _, s := range []error{ErrLockTimeout, ErrUnknownRelease, ErrDirty, ErrGate, ErrRole, ErrNoDSN, ErrInvalidIndex} {
		if errors.Is(err, s) {
			return s.Error()
		}
	}
	return "migrate: failed (details withheld)"
}
