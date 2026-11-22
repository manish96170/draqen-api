package reqctx

import (
	"sync"
	"testing"
)

func TestCostConcurrentAccumulation(t *testing.T) {
	var c Cost
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Add(0.5)
			c.Items(2)
		}()
	}
	wg.Wait()
	if c.Total() != 50 || c.Count() != 200 {
		t.Fatalf("total=%v count=%v", c.Total(), c.Count())
	}
	c.Add(-3)
	c.Items(-1)
	if c.Total() != 50 || c.Count() != 200 {
		t.Fatal("negative input must be ignored")
	}
}
