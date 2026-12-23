package usage

import (
	"context"
	"testing"
)

// RULE-11 and the event catalogue enum: api_requests (throttled), exports (blocked), webhooks (informational).
func TestRemainingCatalogueResourcesCross(t *testing.T) {
	cases := []struct {
		metric, key, resource, behavior string
	}{
		{"api_requests", "api.rate_multiplier", "api_requests", BehaviorThrottled},
		{"export_bytes", "export.max_bytes", "exports", BehaviorBlocked},
		{"webhook_deliveries", "webhooks.max_count", "webhooks", BehaviorInformational},
	}
	for _, c := range cases {
		t.Run(c.resource, func(t *testing.T) {
			r := newRig(t, Config{})
			ctx := context.Background()
			r.lim.set(c.key, 100)
			for _, n := range []int64{79, 1, 15, 5} {
				r.e.Add(ws, c.metric, "", n)
				if err := r.e.Flush(ctx); err != nil {
					t.Fatal(err)
				}
			}
			got := r.cr.kinds()
			if got[KindWarning80] != 1 || got[KindWarning95] != 1 || got[KindLimitReached] != 1 {
				t.Fatalf("kinds = %v", got)
			}
			if e := r.cr.emitted[2]; e.Resource != c.resource || e.Behavior != c.behavior || e.Key != c.key {
				t.Fatalf("crossing = %+v", e)
			}
			d, err := r.e.Check(ctx, ws, c.metric, 1)
			if err != nil {
				t.Fatalf("Check must not return ErrNoLimitRule: %v", err)
			}
			if d.Behavior != c.behavior || d.Allowed != (c.behavior == BehaviorInformational) {
				t.Fatalf("decision over the limit = %+v", d)
			}
		})
	}
}
