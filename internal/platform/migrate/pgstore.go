package migrate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// conn is one direct connection with the migrate role; *pgx.Conn satisfies it.
type conn interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// PgStore is the PostgreSQL store. It uses a single connection, so one goroutine at a time.
type PgStore struct {
	c     conn
	clk   clock.Clock
	poll  time.Duration
	sleep func(context.Context, time.Duration) error
}

// NewPgStore wraps conn; clk nil means the system clock.
func NewPgStore(conn conn, clk clock.Clock) *PgStore {
	if clk == nil {
		clk = clock.System()
	}
	return &PgStore{c: conn, clk: clk, poll: 250 * time.Millisecond, sleep: sleepCtx}
}

func (s *PgStore) Applied(ctx context.Context) ([]Record, error) {
	rows, err := s.c.Query(ctx, `SELECT module, version, name, phase, checksum, release, applied_at, duration_ms, dirty FROM platform.schema_migrations ORDER BY module, version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		var r Record
		var ph string
		if err := rows.Scan(&r.Module, &r.Version, &r.Name, &ph, &r.Checksum, &r.Release, &r.AppliedAt, &r.DurationMS, &r.Dirty); err != nil {
			return nil, err
		}
		r.Phase = Phase(ph)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PgStore) MinCompatible(ctx context.Context, release string) (string, error) {
	var v string
	err := s.c.QueryRow(ctx, `SELECT min_compatible_release FROM platform.app_releases WHERE release = $1`, release).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrUnknownRelease
	}
	return v, err
}

func (s *PgStore) Apply(ctx context.Context, f File, release string) (Record, error) {
	if f.NoTx {
		return applyNoTx(ctx, s.c, s.clk, f, release, func() error { return s.verifyIndexes(ctx, f) })
	}
	return inTx(ctx, s.c, f, func(tx pgx.Tx) (Record, error) { return applyTx(ctx, tx, s.clk, f, release) })
}

func (s *PgStore) Revert(ctx context.Context, f File) error {
	del := func(x execer) error {
		_, err := x.Exec(ctx, `DELETE FROM platform.schema_migrations WHERE module = $1 AND version = $2`, f.Module, f.Version)
		return err
	}
	if f.NoTx {
		if _, err := s.c.Exec(ctx, `UPDATE platform.schema_migrations SET dirty = true WHERE module = $1 AND version = $2`, f.Module, f.Version); err != nil {
			return stepErr(f, err)
		}
		for _, st := range f.Down {
			if _, err := s.c.Exec(ctx, st); err != nil {
				return stepErr(f, err)
			}
		}
		return del(s.c)
	}
	_, err := inTx(ctx, s.c, f, func(tx pgx.Tx) (Record, error) {
		for _, st := range f.Down {
			if _, err := tx.Exec(ctx, st); err != nil {
				return Record{}, stepErr(f, err)
			}
		}
		return Record{}, del(tx)
	})
	return err
}

func (s *PgStore) Forget(ctx context.Context, module string, version int64) error {
	tag, err := s.c.Exec(ctx, `DELETE FROM platform.schema_migrations WHERE module = $1 AND version = $2 AND dirty`, module, version)
	if err == nil && tag.RowsAffected() != 1 {
		err = fmt.Errorf("migrate: %s@%d is not a dirty record", module, version)
	}
	return err
}

func inTx(ctx context.Context, c conn, f File, fn func(pgx.Tx) (Record, error)) (Record, error) {
	tx, err := c.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Record{}, stepErr(f, err)
	}
	r, err := fn(tx)
	if err == nil {
		if err = tx.Commit(ctx); err != nil {
			err = stepErr(f, err)
		}
	}
	if err != nil {
		rb, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rb)
		return Record{}, err
	}
	return r, nil
}
