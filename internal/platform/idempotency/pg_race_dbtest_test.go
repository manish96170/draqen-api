//go:build dbtest

package idempotency_test

import (
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestPGConcurrentBeginsOneOwnerAndRowLock(t *testing.T) {
	env := startPG(t, 30*time.Second)
	k := env.key("race")
	var wg sync.WaitGroup
	var mu sync.Mutex
	owners, busy := 0, 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := env.store.Begin(bg, k, []byte("h"))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && h.Replay == nil:
				owners++
			case codeOf(err) == apperr.CodeRequestInProgress:
				busy++
			default:
				t.Errorf("unexpected: %+v %v", h, err)
			}
		}()
	}
	wg.Wait()
	if owners != 1 || busy != 19 {
		t.Fatalf("owners %d busy %d", owners, busy)
	}
	// a Begin while the owner's chunk transaction holds the row answers request_in_progress at once (NOWAIT)
	k2 := env.key("lock")
	o := env.begin(t, k2, "h")
	env.fake.Advance(31 * time.Second)
	err := env.chunk(o.Claim, 0, "x", func(db.Tx) {
		start := time.Now()
		_, err := env.store.Begin(bg, k2, []byte("h"))
		if codeOf(err) != apperr.CodeRequestInProgress || time.Since(start) > 1500*time.Millisecond {
			t.Errorf("Begin during an open chunk: %v after %v", err, time.Since(start))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}
