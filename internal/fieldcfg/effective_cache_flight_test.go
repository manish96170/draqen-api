package fieldcfg_test

import (
	"context"
	"runtime"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// blockFolder blocks its first fold until released and records the epoch each fold ran at.
type blockFolder struct {
	st      *memStore
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	epochs  []int64
}

func (f *blockFolder) Effective(_ context.Context, _ db.Querier, ws, team uuid.UUID, it *uuid.UUID) (*fieldcfg.Effective, error) {
	f.st.mu.Lock()
	ep := f.st.epoch[ws]
	f.st.mu.Unlock()
	f.mu.Lock()
	f.epochs = append(f.epochs, ep)
	f.mu.Unlock()
	f.once.Do(func() {
		close(f.started)
		<-f.release
	})
	return &fieldcfg.Effective{TeamID: team, IssueTypeID: it, ETag: "e"}, nil
}

func TestEpochBumpDuringBlockedFlightIsNeverServedStale(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	st := newStore()
	st.epoch[ws] = 1
	f := &blockFolder{st: st, started: make(chan struct{}), release: make(chan struct{})}
	c, _ := fieldcfg.NewCache(memDB{}, st, f)
	var wg sync.WaitGroup
	got := make(chan int64, 16)
	call := func() {
		defer wg.Done()
		e, err := c.Effective(context.Background(), ws, team, nil)
		if err != nil {
			t.Error(err)
			return
		}
		got <- e.Epoch
	}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go call()
	}
	<-f.started
	for st.reads.Load() < 6 { // five callers read at epoch 1, plus the blocked run
		runtime.Gosched()
	}
	st.mu.Lock()
	st.epoch[ws] = 2
	st.mu.Unlock()
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go call()
	}
	close(f.release)
	wg.Wait()
	close(got)
	for ep := range got {

		if ep != 2 {
			t.Fatalf("a caller received epoch %d after the bump to 2 (folds %v)", ep, f.epochs)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.epochs) != 2 || f.epochs[0] != 1 || f.epochs[1] != 2 {
		t.Fatalf("folds per epoch = %v, want one fold for epoch 1 and one for epoch 2", f.epochs)
	}
}
