//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

var (
	bg      = context.Background()
	errBoom = errors.New("boom")
	wsA     = uuid.MustParse("00000000-0000-4000-8000-00000000000a")
	wsB     = uuid.MustParse("00000000-0000-4000-8000-00000000000b")
)

// faultPool wraps the real db.DB: lose commits and then reports an error (the lost acknowledgement), crash rolls the transaction back after the
// callback ran, and zone runs every transaction in another session time zone.
type faultPool struct {
	db.DB
	mu          sync.Mutex
	lose, crash bool
	zone        string
}

func (p *faultPool) set(lose, crash bool) { p.mu.Lock(); p.lose, p.crash = lose, crash; p.mu.Unlock() }

func (p *faultPool) take() (lose, crash bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	lose, crash, p.lose, p.crash = p.lose, p.crash, false, false
	return
}

func (p *faultPool) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	lose, crash := p.take()
	err := p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error {
		if p.zone != "" {
			if _, err := tx.Exec(ctx, `SELECT set_config('TimeZone', $1, true)`, p.zone); err != nil {
				return err
			}
		}
		if err := fn(ctx, tx); err != nil || crash {
			return errors.Join(err, map[bool]error{true: errBoom}[crash])
		}
		return nil
	})
	if err == nil && lose {
		return errBoom
	}
	return err
}

func (e env) open(t testing.TB) db.DB {
	t.Helper()
	d, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.app, SystemDSN: e.sys, PoolMax: 20, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func (e env) store(t testing.TB) (*ratelimit.PgStore, *faultPool) {
	t.Helper()
	fp := &faultPool{DB: e.open(t)}
	s, err := ratelimit.NewPgStore(fp, ratelimit.WithOpaqueBatchIDs())
	if err != nil {
		t.Fatal(err)
	}
	return s, fp
}

func (e env) scalar(t testing.TB, sql string, args ...any) (v int64) {
	t.Helper()
	if err := e.admin.QueryRow(bg, sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (e env) exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	if _, err := e.admin.Exec(bg, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func key(ws uuid.UUID, id string) ratelimit.BucketKey {
	return ratelimit.BucketKey{Workspace: ws, Kind: "user", ID: id, Dim: "requests"}
}
