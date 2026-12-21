package obs

import (
	"context"
	"testing"
)

var builtMetrics = []string{"http_5xx_rate", "http_p95_ms", "outbox_lag_seconds", "outbox_unrelayed", "dlq_depth", "job_dead_total",
	"rate_limit_store_errors", "ratelimit_store_errors", "db_pool_in_use", "db_connect_errors", "rls_violation_total", "migration_dirty",
	"authz_cache_hit_ratio"}

func TestMetricSetStaysThirteen(t *testing.T) {
	if len(metricDefaultLevel) != len(builtMetrics) {
		t.Fatalf("metric set changed: %d entries", len(metricDefaultLevel))
	}
	six := 0
	for _, n := range builtMetrics {
		l, ok := metricDefaultLevel[n]
		if !ok {
			t.Fatalf("%s missing from the default-level table", n)
		}
		if l == Minimal {
			six++
		}
	}
	if six != 6 {
		t.Fatalf("%d metrics default-enabled at minimal, want 6", six)
	}
}

func TestOnlySixEmitAtMinimal(t *testing.T) {
	want := map[string]bool{"outbox_lag_seconds": true, "outbox_unrelayed": true, "db_connect_errors": true, "dlq_depth": true,
		"migration_dirty": true, "rls_violation_total": true}
	for _, n := range builtMetrics {
		for _, lvl := range []Level{Minimal, Standard, Full} {
			m, b := newEMF(lvl)
			m.Count(context.Background(), n, 1)
			wantOn := lvl >= Standard || want[n]
			if (b.Len() > 0) != wantOn {
				t.Errorf("%s at %v: emitted=%v want %v", n, lvl, b.Len() > 0, wantOn)
			}
		}
	}
}

func TestUnknownMetricNeedsStandardAndBadLevelIsMinimal(t *testing.T) {
	if DefaultEnabled("requests", Minimal) || !DefaultEnabled("requests", Standard) {
		t.Fatal("unlisted metric must need Standard")
	}
	if DefaultEnabled("http_p95_ms", Level(9)) || !DefaultEnabled("dlq_depth", Level(-1)) {
		t.Fatal("invalid level must behave as Minimal")
	}
}
