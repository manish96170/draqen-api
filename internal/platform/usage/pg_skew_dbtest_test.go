//go:build dbtest

package usage_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// readBarrier pauses a transaction right after it read the component totals, to force the schedule of R2-B03.
type barrierPool struct {
	db.DB
	mu      sync.Mutex
	arrived int
	release chan struct{}
}

type barrierTx struct {
	db.Tx
	p *barrierPool
}

func (p *barrierPool) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return p.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, &barrierTx{tx, p}) })
}

func (t *barrierTx) Participant(key any, create func() any) any {
	return t.Tx.(db.Participating).Participant(key, create)
}

func (t *barrierTx) BeforeCommit(f func(context.Context) error) {
	t.Tx.(db.Participating).BeforeCommit(f)
}

func (t *barrierTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	if contains(b.QueuedQueries[0].SQL, "metric = ANY") {
		t.p.mu.Lock()
		t.p.arrived++
		if t.p.arrived == 2 {
			close(t.p.release)
		}
		t.p.mu.Unlock()
		select {
		case <-t.p.release:
		case <-time.After(1500 * time.Millisecond): // the other transaction is serialised behind a lock: go on (shorter than the 3 s lock_timeout)
		}
	}
	return t.Tx.SendBatch(ctx, b)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// R2-B03: two flushes each adding half of the ai_tokens limit must not both read only their own half.
func TestComponentMetricsCannotSkipTheCrossing(t *testing.T) {
	_, d, _ := newCrossSink(t)
	bp := &barrierPool{DB: mustOpen(t, d), release: make(chan struct{})}
	s, err := usage.NewPgSink(bp, usage.WithCrossings(evDeps()))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, metric := range []string{"ai_tokens_in", "ai_tokens_out"} {
		m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: limit100{}})
		if err != nil {
			t.Fatal(err)
		}
		m.Add(bg, wsA, metric, "", 50)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.Flush(evCtx()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	want(t, d, wsA, "usage_events", 3)
}
