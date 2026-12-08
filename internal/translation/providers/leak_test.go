package providers_test

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

func TestChainConcurrentNoGoroutineLeak(t *testing.T) {
	ch, _ := chainOf(t, providers.ChainConfig{CallTimeout: 5 * time.Millisecond, Retries: 1, MaxCalls: 8, Backoff: time.Millisecond},
		spec{"a", 1, fake.Slow(providers.KindGoogle, time.Hour)},
		spec{"b", 2, fake.Flaky(providers.KindDeepL, 3)},
		spec{"c", 3, fake.New(providers.KindBedrock, true)})
	before := runtime.NumGoroutine()
	var wg sync.WaitGroup
	for g := 0; g < 20; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			if g%4 == 0 {
				go cancel()
			}
			_, _ = ch.Translate(ctx, in("x", "y"))
			cancel()
		}(g)
	}
	wg.Wait()
	// poll until the count is back to the baseline; the 10 s is a failure cut-off, not a delay
	deadline := time.Now().Add(10 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("goroutines %d -> %d", before, n)
	}
}
