package migrate

import (
	"cmp"
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// LambdaLockWait is how long an action waits for the advisory lock before it answers migration_locked (F27 8.6: 60 s).
const LambdaLockWait = 60 * time.Second

// LambdaDeps is what the migrate Lambda hands to the actions. Every secret arrives through a function that resolves it when an action needs it, so a
// status call never reads the bootstrap principal and nothing is read at cold start.
type LambdaDeps struct {
	DSN          func(ctx context.Context) (string, error) // the direct draqen_migrate DSN
	BootstrapDSN func(ctx context.Context) (string, error) // the CREATEROLE principal of the roles action; nil means the action is refused
	Dir          string                                    // migrations root; empty means DefaultDir
	ScriptPath   string                                    // roles script; empty means DefaultRolesScript
	Release      string                                    // the release of this deploy (APP_RELEASE or RELEASE)
	Refs         map[string]string                         // login role to secret reference
	Resolve      Resolver                                  // resolves a reference (Secrets Manager or SSM in the Lambda)
	IAM          bool                                      // DB_AUTH=iam: the roles action refuses it
	Verify       func(ctx context.Context, c *pgx.Conn) error
	Clock        clock.Clock
	LockWait     time.Duration // zero means LambdaLockWait
	open         func(ctx context.Context, dsn string) (store, func(), error)
}

type lambdaBackend struct{ d LambdaDeps }

// NewLambdaBackend is the production Backend: it dials the migrate role directly (Dial refuses a pooler, a proxy and a request role), takes the
// advisory lock of lock.go for every change and reports every failure as an *ActionError with fixed text.
func NewLambdaBackend(d LambdaDeps) Backend {
	if d.LockWait <= 0 {
		d.LockWait = LambdaLockWait
	}
	if d.open == nil {
		d.open = openPg
	}
	if d.Dir == "" {
		d.Dir = DefaultDir
	}
	return lambdaBackend{d}
}

// failure turns any error of a run into an ActionError whose text is Reason(err) (typed errors of this package only).
func failure(code string, err error) error {
	var ae *ActionError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ae):
		return ae
	case errors.Is(err, ErrLockTimeout):
		return actionErr(CodeLocked, "another migration run holds the lock; try again later", err)
	case errors.Is(err, ErrGate):
		return actionErr(CodeContractBlocked, "a contract file is not allowed to run yet (run check-contract)", err)
	}
	return actionErr(code, Reason(err), err)
}

func (b lambdaBackend) dsn(ctx context.Context) (string, error) {
	if b.d.DSN == nil {
		return "", actionErr(CodeConfig, "the migration DSN is not configured", nil)
	}
	dsn, err := b.d.DSN(ctx)
	if err != nil || dsn == "" {
		return "", actionErr(CodeConfig, "the migration DSN could not be read", err)
	}
	return dsn, nil
}

func (b lambdaBackend) release(ev string, need bool) (string, error) {
	rel := cmp.Or(ev, b.d.Release)
	if rel == "" && !need {
		return "0.0.0", nil
	}
	if _, err := ParseSemver(rel); err != nil {
		return "", actionErr(CodeConfig, "the release is not set or not MAJOR.MINOR.PATCH (APP_RELEASE or the release field)", nil)
	}
	return rel, nil
}

// runner opens the store and loads the files; the caller must call closeFn.
func (b lambdaBackend) runner(ctx context.Context, release string, contract bool) (*Runner, store, func(), error) {
	dsn, err := b.dsn(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	st, closeFn, err := b.d.open(ctx, dsn)
	if err != nil {
		return nil, nil, nil, failure(CodeMigrate, err)
	}
	r, err := New(st, os.DirFS(b.d.Dir), Options{Release: release, Contract: contract, LockWait: b.d.LockWait})
	if err != nil {
		closeFn()
		return nil, nil, nil, failure(CodeMigrate, err)
	}
	return r, st, closeFn, nil
}

func (b lambdaBackend) Up(ctx context.Context, release string, contract bool) ([]Record, error) {
	rel, err := b.release(release, true)
	if err != nil {
		return nil, err
	}
	dsn, err := b.dsn(ctx)
	if err != nil {
		return nil, err
	}
	recs, err := Up(ctx, UpParams{DSN: dsn, Dir: b.d.Dir, Release: rel, LockWait: b.d.LockWait, Contract: contract, Clock: b.d.Clock, open: b.d.open})
	return recs, failure(CodeMigrate, err)
}

func (b lambdaBackend) Status(ctx context.Context) ([]StatusRow, error) {
	rel, _ := b.release("", false)
	r, _, closeFn, err := b.runner(ctx, rel, false)
	if err != nil {
		return nil, err
	}
	defer closeFn()
	rows, err := r.Status(ctx)
	return rows, failure(CodeMigrate, err)
}

func (b lambdaBackend) CheckContract(ctx context.Context, release string) (ContractReport, error) {
	rel, err := b.release(release, true)
	if err != nil {
		return ContractReport{}, err
	}
	r, _, closeFn, err := b.runner(ctx, rel, true)
	if err != nil {
		return ContractReport{}, err
	}
	defer closeFn()
	rep, err := r.CheckContract(ctx)
	return rep, failure(CodeMigrate, err)
}

// Bootstrap makes sure schema platform and platform.schema_migrations exist (BootstrapSQL, idempotent), under the advisory lock. Seeding instance
// settings and the first workspace is not part of it (see the unit notes).
func (b lambdaBackend) Bootstrap(ctx context.Context) error {
	rel, _ := b.release("", false)
	r, st, closeFn, err := b.runner(ctx, rel, false)
	if err != nil {
		return err
	}
	defer closeFn()
	unlock, err := st.Lock(ctx, r.opt.LockWait)
	if err != nil {
		return failure(CodeMigrate, err)
	}
	defer unlock()
	return failure(CodeMigrate, st.Bootstrap(ctx))
}

func (b lambdaBackend) Roles(ctx context.Context) error {
	if b.d.BootstrapDSN == nil {
		return actionErr(CodeConfig, "the roles action needs DB_BOOTSTRAP_DSN_SSM (the CREATEROLE principal)", nil)
	}
	dsn, err := b.d.BootstrapDSN(ctx)
	if err != nil || dsn == "" {
		return actionErr(CodeConfig, "the bootstrap DSN could not be read", err)
	}
	err = Roles(ctx, RolesParams{DSN: dsn, ScriptPath: b.d.ScriptPath, Refs: b.d.Refs, Resolve: b.d.Resolve, IAM: b.d.IAM, LockWait: b.d.LockWait, Verify: b.d.Verify})
	return failure(CodeRoles, err)
}
