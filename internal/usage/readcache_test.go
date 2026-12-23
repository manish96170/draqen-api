package usage

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// blockingStore returns the total it had when Total was entered, then waits for release: a read that started before a flush commit.
type blockingStore struct {
	*fakeStore
	entered chan struct{}
	release chan struct{}
	block   bool
}

func (s *blockingStore) Total(ctx context.Context, w uuid.UUID, p time.Time, metric, dim string) (int64, error) {
	v, err := s.fakeStore.Total(ctx, w, p, metric, dim)
	if s.block {
		s.block = false
		s.entered <- struct{}{}
		<-s.release
	}
	return v, err
}

func (s *blockingStore) SetGauge(ctx context.Context, tx pgx.Tx, r Row) (Stored, error) {
	return s.fakeStore.SetGauge(ctx, tx, r)
}

// A load that started before a flush must not be cached: its value predates the commit, and caching it for 30 s would let Check keep
// admitting against an obsolete total.
func TestInFlightLoadIsNotCachedAcrossFlush(t *testing.T) {
	r := newRig(t, Config{})
	bs := &blockingStore{fakeStore: r.st, entered: make(chan struct{}), release: make(chan struct{}), block: true}
	r.e.d.Store = bs
	ctx := context.Background()
	r.e.Add(ws, "translation_chars", "", 40)
	done := make(chan Reading)
	go func() {
		rd, err := r.e.Read(ctx, ws, "translation_chars", "")
		if err != nil {
			t.Error(err)
		}
		done <- rd
	}()
	<-bs.entered // the reader holds a pre-flush total of 0
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	close(bs.release)
	rd := <-done
	if rd.Value != 40 {
		t.Fatalf("the interrupted read must repeat after the flush, got %+v", rd)
	}
	again, _ := r.e.Read(ctx, ws, "translation_chars", "")
	if again.Stored != 40 || again.Value != 40 {
		t.Fatalf("a stale total was cached: %+v", again)
	}
}

func TestReadCacheDoesNotStoreAfterClear(t *testing.T) {
	c := newReadCache(10, time.Hour)
	k := ck(1)
	v, _ := c.get(k, t0, func() (int64, error) {
		c.clear() // a flush lands while the load is in flight
		return 5, nil
	})
	if v != 5 {
		t.Fatalf("v = %d", v)
	}
	got, _ := c.get(k, t0, func() (int64, error) { return 9, nil })
	if got != 9 {
		t.Fatalf("a load that straddled clear was cached: %d", got)
	}
}

// Between drain and the end of Apply the drained cells are in neither the buffer nor the store: Read must still count them.
func TestReadCountsCellsInFlight(t *testing.T) {
	r := newRig(t, Config{})
	r.e.Add(ws, "translation_chars", "", 25)
	r.e.buf.drain() // a flush in progress
	rd, err := r.e.Read(context.Background(), ws, "translation_chars", "")
	if err != nil || rd.Value != 25 {
		t.Fatalf("in-flight cells vanished from the read: %+v %v", rd, err)
	}
	r.e.buf.settle()
	if rd, _ = r.e.Read(context.Background(), ws, "translation_chars", ""); rd.Value != 0 {
		t.Fatalf("settled: %+v", rd)
	}
}
