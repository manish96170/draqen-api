package obs

// MetricSpec is one row of the per-metric dimension table (docs lane A DECISIONS, Dec 17 2026, M03; Michael's call, derived from B93, QA-5).
// Dims are the only CloudWatch dimension keys the metric may carry; MaxSeries is the documented cardinality bound (data only, not enforced here).
type MetricSpec struct {
	Unit      string
	Dims      []string
	MaxSeries int
}

// metricSpecs holds the 13 built metrics. An emitted metric carries only its own Dims; any other key is dropped (id-like keys stay EMF properties).
var metricSpecs = map[string]MetricSpec{
	"outbox_lag_seconds":      {"Count", nil, 1},
	"outbox_unrelayed":        {"Count", nil, 1},
	"db_connect_errors":       {"Count", []string{"service"}, 8},
	"dlq_depth":               {"Count", []string{"queue"}, 12},
	"rls_violation_total":     {"Count", nil, 1},
	"migration_dirty":         {"Count", nil, 1},
	"http_5xx_rate":           {"Count", []string{"route"}, 12},
	"http_p95_ms":             {"Milliseconds", []string{"route"}, 12},
	"job_dead_total":          {"Count", []string{"queue"}, 12},
	"rate_limit_store_errors": {"Count", nil, 1},
	"ratelimit_store_errors":  {"Count", nil, 1},
	"db_pool_in_use":          {"Count", []string{"service"}, 8},
	"authz_cache_hit_ratio":   {"Count", nil, 1},
}

// dimAllowed reports whether the normalised key n may be a CloudWatch dimension of metric. Metrics outside the table (not one of the 13)
// keep the former global list, so existing callers of other metrics are unchanged.
func dimAllowed(metric, n string) bool {
	spec, ok := metricSpecs[metric]
	if !ok {
		return fallbackDimKeys[n]
	}
	for _, d := range spec.Dims {
		if d == n {
			return true
		}
	}
	return false
}
