package usage

import (
	"context"
	"testing"
)

// Soft overshoot (RULE-8): N instances each check against their own buffer, so the true total can exceed the limit by at most
// instances x (increments admitted between two flushes of one instance).
func TestSoftOvershootWithinBound(t *testing.T) {
	const instances, flushAt, limit = 5, 20, 1000
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", limit)
	engines := make([]*Engine, instances)
	for i := range engines {
		e, err := New(Deps{Store: r.st, Crossings: r.cr, Limits: r.lim, Clock: r.clk, Config: Config{FlushAt: 1 << 30}})
		if err != nil {
			t.Fatal(err)
		}
		engines[i] = e
	}
	admitted := int64(0)
	for round := 0; round < 200; round++ {
		for _, e := range engines {
			for i := 0; i < flushAt; i++ { // each instance admits up to flushAt units before its flush
				if d, err := e.Check(ctx, ws, "translation_chars", 1); err == nil && d.Allowed {
					e.Add(ws, "translation_chars", "", 1)
					admitted++
				}
			}
		}
		for _, e := range engines {
			if err := e.Flush(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	if over := admitted - limit; over < 0 || over > int64(instances*flushAt) {
		t.Fatalf("admitted %d over the limit %d, bound %d", admitted, limit, instances*flushAt)
	}
}
