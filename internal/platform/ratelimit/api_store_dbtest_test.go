//go:build dbtest

package ratelimit_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit/storetest"
)

// openAPI is a db.DB of the api profile: the app pool only, no system pool, so nothing here can reach a system transaction. Every call opens its own
// pool (its own connections), so a "restart" shares nothing with the object before it but the database.
func (e env) openAPI(t testing.TB) *faultPool {
	t.Helper()
	d, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileAPI, AppDSN: e.app, PoolMax: 20, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return &faultPool{DB: d}
}

// idMap gives the opaque batch names of the conformance suite a stable UUIDv7 each (the function accepts only UUIDv7 ids).
type idMap struct {
	mu sync.Mutex
	m  map[string]string
}

func (i *idMap) of(name string) string {
	if name == "" {
		return ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.m == nil {
		i.m = map[string]string{}
	}
	if i.m[name] == "" {
		i.m[name] = ids.New().String()
	}
	return i.m[name]
}

// txAdapter is the ONLY thing between the suite and APIStore: one transaction per call, opened for the workspace of the first item, the whole call inside
// it. It never splits or regroups a call, so a mixed-workspace call reaches the store as it is and is refused there.
type txAdapter struct {
	s   *ratelimit.APIStore
	d   db.DB
	ids *idMap
}

func (a txAdapter) Merge(ctx context.Context, ds []ratelimit.Delta) (out []ratelimit.Merged, err error) {
	if len(ds) == 0 {
		return []ratelimit.Merged{}, nil
	}
	in := append([]ratelimit.Delta(nil), ds...)
	for i := range in {
		in[i].Batch = a.ids.of(in[i].Batch)
	}
	err = a.d.WithTx(ctx, db.TxOptions{Workspace: ds[0].Key.Workspace}, func(ctx context.Context, tx db.Tx) (err error) {
		out, err = a.s.MergeTx(ctx, in)
		return err
	})
	return out, err
}

func (a txAdapter) AddUsage(ctx context.Context, rows []ratelimit.UsageRow) error {
	if len(rows) == 0 {
		return nil
	}
	in := append([]ratelimit.UsageRow(nil), rows...)
	for i := range in {
		in[i].Batch = a.ids.of(in[i].Batch)
	}
	return a.d.WithTx(ctx, db.TxOptions{Workspace: rows[0].Workspace}, func(ctx context.Context, tx db.Tx) error { return a.s.AddUsageTx(ctx, in) })
}

// TestAPIStorePassesConformance runs the U19 contract suite against APIStore over the real roles and migrations. Reopen builds a NEW pool and a NEW
// store (fresh connections), and the lost acknowledgement commits and then fails, as in the PgStore run.
func TestAPIStorePassesConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Env {
		e := startPG(t)
		f, names := &frozen{e: e}, &idMap{}
		fp := e.openAPI(t)
		wrap := func(d db.DB) ratelimit.Store { return frozenStore{txAdapter{ratelimit.NewAPIStore(), d, names}, f, t} }
		return storetest.Env{
			Store:           wrap(fp),
			Reopen:          func() ratelimit.Store { return wrap(e.openAPI(t)) },
			SetNow:          func(now time.Time) { f.setNow(t, now) },
			Lose:            func() { fp.set(true, false) },
			Rows:            func() []ratelimit.UsageRow { return usageRows(t, e) },
			SingleWorkspace: true,
		}
	})
}
