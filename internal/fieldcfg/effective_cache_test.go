package fieldcfg_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type memDB struct{ db.DB }
type memTx struct{ db.Tx }

func (memDB) WithTx(ctx context.Context, _ db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return fn(ctx, memTx{})
}

type memStore struct {
	reads atomic.Int32
	mu    sync.Mutex
	epoch map[uuid.UUID]int64
	rows  map[string]*fieldcfg.CacheRow
	locks map[string]*sync.Mutex
}

func newStore() *memStore {
	return &memStore{epoch: map[uuid.UUID]int64{}, rows: map[string]*fieldcfg.CacheRow{}, locks: map[string]*sync.Mutex{}}
}

func k(ws, team uuid.UUID) string { return ws.String() + team.String() }

func (s *memStore) Epoch(_ context.Context, _ db.Querier, ws uuid.UUID) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch[ws], nil
}

func (s *memStore) Get(_ context.Context, _ db.Querier, ws, team uuid.UUID, _ *uuid.UUID) (*fieldcfg.CacheRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.reads.Add(1) // counted once the row is read, so a counted read cannot see a later write
	return s.rows[k(ws, team)], nil
}

func (s *memStore) Lock(context.Context, db.Tx, uuid.UUID, uuid.UUID, *uuid.UUID) error { return nil }

func (s *memStore) Put(_ context.Context, _ db.Querier, ws, team uuid.UUID, _ *uuid.UUID, row fieldcfg.CacheRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.rows[k(ws, team)]; old != nil && old.Epoch > row.Epoch {
		return nil
	}
	s.rows[k(ws, team)] = &row
	return nil
}

type countFolder struct {
	n    atomic.Int32
	fail map[uuid.UUID]error
	gate chan struct{}
}

func (f *countFolder) Effective(_ context.Context, _ db.Querier, ws, team uuid.UUID, it *uuid.UUID) (*fieldcfg.Effective, error) {
	f.n.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	if err := f.fail[ws]; err != nil {
		return nil, err
	}
	return &fieldcfg.Effective{TeamID: team, IssueTypeID: it, ETag: ws.String()[:8]}, nil
}

func TestCacheHitThenStaleEpochRecomputes(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	st, f := newStore(), &countFolder{}
	st.epoch[ws] = 1
	c, err := fieldcfg.NewCache(memDB{}, st, f)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err = c.Effective(ctx, ws, team, nil); err != nil {
			t.Fatal(err)
		}
	}
	if f.n.Load() != 1 {
		t.Fatalf("folds = %d, want 1", f.n.Load())
	}
	st.epoch[ws] = 2
	e, err := c.Effective(ctx, ws, team, nil)
	if err != nil || e.Epoch != 2 || f.n.Load() != 2 {
		t.Fatalf("epoch %d folds %d err %v", e.Epoch, f.n.Load(), err)
	}
}

func TestSingleFlightColdKeyFoldsExactlyOnce(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	st, f := newStore(), &countFolder{gate: make(chan struct{})}
	st.epoch[ws] = 1
	c, _ := fieldcfg.NewCache(memDB{}, st, f)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e, err := c.Effective(context.Background(), ws, team, nil); err != nil || e.Epoch != 1 {
				t.Errorf("%v %v", e, err)
			}
		}()
	}
	close(f.gate)
	wg.Wait()
	if n := f.n.Load(); n != 1 {
		t.Fatalf("folds = %d, want exactly 1", n)
	}
}

func TestOneTenantFailureDoesNotPoisonAnother(t *testing.T) {
	a, b, team := uuid.New(), uuid.New(), uuid.New()
	st, f := newStore(), &countFolder{fail: map[uuid.UUID]error{a: errors.New("boom")}}
	st.epoch[a], st.epoch[b] = 1, 1
	c, _ := fieldcfg.NewCache(memDB{}, st, f)
	if _, err := c.Effective(context.Background(), a, team, nil); err == nil {
		t.Fatal("tenant a must fail")
	}
	e, err := c.Effective(context.Background(), b, team, nil)
	if err != nil || e.ETag != b.String()[:8] {
		t.Fatalf("tenant b: %v %v", e, err)
	}
	if _, err = c.Effective(context.Background(), a, team, nil); err == nil {
		t.Fatal("a failure is not cached as success")
	}
}

func TestEpochBumpDuringFlightIsNotServedStale(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	st, f := newStore(), &countFolder{}
	st.epoch[ws] = 1
	c, _ := fieldcfg.NewCache(memDB{}, st, f)
	if _, err := c.Effective(context.Background(), ws, team, nil); err != nil {
		t.Fatal(err)
	}
	e, err := c.Recompute(context.Background(), ws, team, nil, 5)
	if err == nil && e.Epoch < 5 {
		t.Fatal("served an effective config older than the epoch the caller read")
	}
}

func TestNewCacheRejectsNil(t *testing.T) {
	if _, err := fieldcfg.NewCache(nil, nil, nil); !errors.Is(err, fieldcfg.ErrBadCache) {
		t.Fatal(err)
	}
}
