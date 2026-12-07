//go:build dbtest

package ratelimit_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit/storetest"
)

func (e env) apiDB(t testing.TB) db.DB {
	t.Helper()
	d, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileAPI, AppDSN: e.app, PoolMax: 20, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// reqStore is what the api adapter does for the engine: every store call runs inside one request transaction of the workspace of its rows.
type reqStore struct {
	*ratelimit.APIStore
	d    db.DB
	mu   *sync.Mutex
	lose *bool
}

func (s reqStore) lost() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if *s.lose {
		*s.lose = false
		return errBoom
	}
	return nil
}

func (s reqStore) Merge(ctx context.Context, d []ratelimit.Delta) ([]ratelimit.Merged, error) {
	m, err := s.APIStore.Merge(ctx, d)
	if err == nil && len(d) > 0 && d[0].Batch != "" {
		err = s.lost()
	}
	return m, err
}

func (s reqStore) AddUsage(ctx context.Context, rows []ratelimit.UsageRow) error {
	by := map[string][]ratelimit.UsageRow{}
	for _, r := range rows {
		by[r.Workspace.String()] = append(by[r.Workspace.String()], r)
	}
	for _, g := range by {
		err := s.d.WithTx(ctx, db.TxOptions{Workspace: g[0].Workspace}, func(ctx context.Context, _ db.Tx) error { return s.APIStore.AddUsage(ctx, g) })
		if err != nil {
			return err
		}
	}
	return s.lost()
}

func TestAPIStorePassesConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Env {
		e := startPG(t)
		clk := clock.Fake(storetest.T0)
		var mu sync.Mutex
		lose := false
		base := reqStore{ratelimit.NewAPIStore(ratelimit.WithAPIClock(clk)), e.apiDB(t), &mu, &lose}
		return storetest.Env{Store: base, Reopen: func() ratelimit.Store { return base }, SetNow: clk.Set,
			Lose: func() { mu.Lock(); lose = true; mu.Unlock() }, Rows: func() []ratelimit.UsageRow { return usageRows(t, e) }}
	})
}

func (e env) inTx(t testing.TB, d db.DB, ws db.TxOptions, fn func(context.Context) error) error {
	t.Helper()
	return d.WithTx(bg, ws, func(ctx context.Context, _ db.Tx) error { return fn(ctx) })
}
