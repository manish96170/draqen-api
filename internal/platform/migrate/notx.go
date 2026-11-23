package migrate

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// execer is satisfied by pgx.Tx and *pgx.Conn.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

const (
	insertSQL = `INSERT INTO platform.schema_migrations (module, version, name, phase, checksum, release, duration_ms, dirty) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`
	cleanSQL  = `UPDATE platform.schema_migrations SET dirty = false, duration_ms = $3 WHERE module = $1 AND version = $2 AND dirty`
)

func stepErr(f File, err error) error {
	code := "unknown"
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		code = pe.Code
	}
	return &StepError{Module: f.Module, Version: f.Version, Name: f.Name, Code: code, cause: err}
}

func record(f File, release string, ms int, dirty bool) Record {
	return Record{Module: f.Module, Version: f.Version, Name: f.Name, Phase: f.Phase, Checksum: f.Checksum, Release: release, DurationMS: ms, Dirty: dirty}
}

func insertRec(ctx context.Context, x execer, r Record) error {
	_, err := x.Exec(ctx, insertSQL, r.Module, r.Version, r.Name, string(r.Phase), r.Checksum, r.Release, r.DurationMS, r.Dirty)
	return err
}

// applyNoTx runs a `-- +notx` file: the record is inserted dirty first (a failure or crash leaves it dirty and blocks
// further runs until repair), every statement runs on its own, every index it built must be valid, then the dirty flag is cleared.
func applyNoTx(ctx context.Context, x execer, clk clock.Clock, f File, release string, verify func() error) (Record, error) {
	if err := insertRec(ctx, x, record(f, release, 0, true)); err != nil {
		return Record{}, stepErr(f, err)
	}
	start := clk.Now()
	for _, st := range f.Up {
		if _, err := x.Exec(ctx, st); err != nil {
			return Record{}, stepErr(f, err)
		}
	}
	if err := verify(); err != nil {
		return Record{}, err
	}
	ms := int(clk.Now().Sub(start).Milliseconds())
	if _, err := x.Exec(ctx, cleanSQL, f.Module, f.Version, ms); err != nil {
		return Record{}, stepErr(f, err)
	}
	return record(f, release, ms, false), nil
}

// applyTx runs a normal file inside the caller's transaction and inserts the record last.
func applyTx(ctx context.Context, x execer, clk clock.Clock, f File, release string) (Record, error) {
	start := clk.Now()
	for _, st := range f.Up {
		if _, err := x.Exec(ctx, st); err != nil {
			return Record{}, stepErr(f, err)
		}
	}
	r := record(f, release, int(clk.Now().Sub(start).Milliseconds()), false)
	if err := insertRec(ctx, x, r); err != nil {
		return Record{}, stepErr(f, err)
	}
	return r, nil
}
