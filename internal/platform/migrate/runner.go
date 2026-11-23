package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"time"
)

// Options configures a Runner. Release is required (the app semver recorded with each applied file).
type Options struct {
	Release  string
	Contract bool          // also run pending contract files, each behind its gate
	LockWait time.Duration // zero means DefaultLockWait
}

// DefaultLockWait bounds the wait for the advisory lock.
const DefaultLockWait = 5 * time.Minute

var releaseOptRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

// Runner applies migrations through a store (F00 8.6).
type Runner struct {
	st    store
	mods  []Module
	files []File
	opt   Options
}

// New loads modules.yaml and all files from root and validates opt. A zero Options (no release) is an error.
func New(st store, root fs.FS, opt Options) (*Runner, error) {
	if st == nil {
		return nil, errors.New("migrate: nil store")
	}
	if !releaseOptRE.MatchString(opt.Release) {
		return nil, errors.New("migrate: Options.Release is required (for example 1.4.0)")
	}
	if opt.LockWait < 0 || opt.LockWait > time.Hour {
		return nil, errors.New("migrate: Options.LockWait must be between 0 and 1h")
	}
	if opt.LockWait == 0 {
		opt.LockWait = DefaultLockWait
	}
	mods, files, err := Load(root)
	if err != nil {
		return nil, err
	}
	return &Runner{st: st, mods: mods, files: files, opt: opt}, nil
}

// prepare takes the lock, bootstraps and returns the applied records; the caller must call release.
func (r *Runner) prepare(ctx context.Context) (func(), []Record, error) {
	rel, err := r.st.Lock(ctx, r.opt.LockWait)
	if err != nil {
		return nil, nil, err
	}
	var applied []Record
	if err = r.st.Bootstrap(ctx); err == nil {
		applied, err = r.st.Applied(ctx)
	}
	if err != nil {
		rel()
		return nil, nil, err
	}
	return rel, applied, nil
}

// Up applies pending expand files (and contract files with Options.Contract) in order and returns what it applied.
// All gates are checked before the first file runs, so a refused contract file leaves the database untouched.
func (r *Runner) Up(ctx context.Context) ([]Record, error) {
	rel, applied, err := r.prepare(ctx)
	if err != nil {
		return nil, err
	}
	defer rel()
	plan, err := BuildPlan(r.mods, r.files, applied, r.opt.Contract)
	if err != nil {
		return nil, err
	}
	if err := r.checkGates(ctx, plan, applied); err != nil {
		return nil, err
	}
	var done []Record
	for _, f := range plan {
		rec, err := r.st.Apply(ctx, f, r.opt.Release)
		if err != nil {
			return done, err
		}
		done = append(done, rec)
	}
	return done, nil
}

func (r *Runner) checkGates(ctx context.Context, plan []File, applied []Record) error {
	min, loaded := "", false
	for _, f := range plan {
		if f.Phase != Contract {
			continue
		}
		if !loaded {
			v, err := r.st.MinCompatible(ctx, r.opt.Release)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrGate, err)
			}
			min, loaded = v, true
		}
		if err := CheckGate(f, applied, min); err != nil {
			return err
		}
	}
	return nil
}
