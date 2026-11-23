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
	if c.Total() != 250 || c.Count() != 200 {
		t.Fatalf("total=%v count=%v", c.Total(), c.Count())
	}
	c.Add(-3)
	c.Items(-1)
	if c.Total() != 250 || c.Count() != 200 {
		t.Fatal("negative input must be ignored")
	}
}

func TestCostItemsAloneAndMixed(t *testing.T) {
	var c Cost
	c.Items(100)
	if c.Total() != 100 || c.Count() != 100 {
		t.Fatalf("Items alone: total=%v count=%v", c.Total(), c.Count())
	}
	c.Add(2.5)
	if c.Total() != 102.5 || c.Count() != 100 {
		t.Fatalf("mixed: total=%v count=%v", c.Total(), c.Count())
	}
}
