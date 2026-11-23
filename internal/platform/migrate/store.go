package migrate

import (
	"context"
	"errors"
	"time"
)

// Phase is the expand/contract phase of a migration file (F00 8.6).
type Phase string

const (
	Expand   Phase = "expand"
	Contract Phase = "contract"
)

// Dep is a `-- +depends: module@version` entry.
type Dep struct {
	Module  string
	Version int64
}

// File is one parsed migration file. Up and Down hold single statements without the semicolon.
type File struct {
	Module, Name, Release, Backfilled string
	Version                           int64
	Phase                             Phase
	NoTx                              bool
	Depends                           []Dep
	Up, Down                          []string
	Checksum                          string
}

// Record mirrors a row of platform.schema_migrations.
type Record struct {
	Module     string
	Version    int64
	Name       string
	Phase      Phase
	Checksum   string
	Release    string
	AppliedAt  time.Time
	DurationMS int
	Dirty      bool
}

// store is the database side of the runner. Implementations are used by one goroutine at a time.
type store interface {
	// Lock takes the session advisory lock, waiting at most wait; release frees it.
	Lock(ctx context.Context, wait time.Duration) (release func(), err error)
	Bootstrap(ctx context.Context) error
	Applied(ctx context.Context) ([]Record, error)
	// MinCompatible returns min_compatible_release of a release row, or ErrUnknownRelease.
	MinCompatible(ctx context.Context, release string) (string, error)
	// Apply runs f.Up and records it (one transaction, or dirty-flag flow for a NoTx file).
	Apply(ctx context.Context, f File, release string) (Record, error)
	// Revert runs f.Down and deletes the record.
	Revert(ctx context.Context, f File) error
	// DropInvalidIndexes drops the listed indexes (quoted names) that exist and are INVALID.
	DropInvalidIndexes(ctx context.Context, names []string) error
	// Forget deletes a dirty record so the file becomes pending again.
	Forget(ctx context.Context, module string, version int64) error
}

var (
	ErrLockTimeout    = errors.New("migrate: advisory lock not acquired in time")
	ErrUnknownRelease = errors.New("migrate: release is not in platform.app_releases")
	ErrDirty          = errors.New("migrate: a dirty migration blocks all runs; inspect it, then run repair")
	ErrGate           = errors.New("migrate: contract gate not satisfied")
	ErrNoDown         = errors.New("migrate: file has no down section or is a contract file")
	ErrMissingFile    = errors.New("migrate: applied migration has no file on disk")
)

// ChecksumError is returned when an applied file differs from its recorded checksum (file contents are never printed).
type ChecksumError struct {
	Module     string
	Version    int64
	Want, Got  string
	NameChange bool
}

func (e *ChecksumError) Error() string {
	return "migrate: applied file " + e.Module + "@" + itoa(e.Version) + " was edited (recorded checksum " + e.Want + ", file " + e.Got + "); merged files are immutable"
}

// StepError wraps a failed apply. Error shows the SQLSTATE only; the foreign error is reachable through Unwrap.
type StepError struct {
	Module  string
	Version int64
	Name    string
	Code    string
	cause   error
}

func (e *StepError) Error() string {
	return "migrate: " + e.Module + "@" + itoa(e.Version) + " " + e.Name + " failed (sqlstate " + e.Code + ")"
}
func (e *StepError) Unwrap() error { return e.cause }
