package obs

// MetricSpec is one row of the per-metric dimension table (docs lane A DECISIONS, Dec 17 2026, M03; Michael's call, derived from B93, QA-5).
// Dims are the only CloudWatch dimension keys the metric may carry; MaxSeries is the documented cardinality bound (data only, not enforced here).
type MetricSpec struct {
	Unit      string
	Dims      []string
	MaxSeries int
}

// metricSpecs holds the 13 built metrics and the extra rows of Dec 24 2026 (QA-11, Michael's call, derived from B93). An emitted metric carries only its own Dims; any other key is dropped (id-like keys stay EMF properties).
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

	"http.requests":                              {"Count", []string{"status"}, 40},
	"consumer_events_total":                      {"Count", []string{"consumer", "outcome"}, 120},
	"consumer_catchup_needed_total":              {"Count", []string{"queue"}, 12},
	"consumer_catchup_bootstrap_replayed_total":  {"Count", []string{"queue"}, 12},
	"consumer_catchup_permanent_total":           {"Count", []string{"queue"}, 12},
	"consumer_catchup_abandoned_total":           {"Count", []string{"queue"}, 12},
	"consumer_catchup_signal_dropped_total":      {"Count", []string{"queue"}, 12},
	"consumer_catchup_unresolved_total":          {"Count", []string{"queue"}, 12},
	"consumer_catchup_abandoned_rows_total":      {"Count", []string{"queue"}, 12},
	"consumer_catchup_abandoned_overflow_total":  {"Count", []string{"queue"}, 12},
	"consumer_catchup_recovered_total":           {"Count", []string{"queue"}, 12},
	"consumer_catchup_abandoned_forgotten_total": {"Count", []string{"queue"}, 12},
	"consumer_catchup_poison_total":              {"Count", []string{"queue"}, 12},
	"consumer_catchup_orphans_leaked_total":      {"Count", []string{"queue"}, 12},
	"consumer_catchup_rejected_total":            {"Count", []string{"queue"}, 12},
	"ratelimit.denied":                           {"Count", []string{"code", "kind"}, 18},
	"entitlement_denied":                         {"Count", []string{"reason"}, 7},
	"flag_evaluations":                           {"Count", []string{"result"}, 2},
	"events_detached_failed_total":               {"Count", []string{"code"}, 7},
	"queue_claimed_total":                        {"Count", []string{"queue"}, 12},
	"queue_lease_lost_total":                     {"Count", []string{"queue"}, 12},
	"queue_poison_total":                         {"Count", []string{"queue"}, 12},
	"queue_claim_errors_total":                   {"Count", []string{"queue"}, 12},
	"queue_reaped_total":                         {"Count", []string{"queue"}, 12},
}

// dimAllowed reports whether the normalised key n may be a CloudWatch dimension of metric. A metric outside the table (not in the table)
// is dimensionless: every dimension key is dropped.
func dimAllowed(metric, n string) bool {
	spec, ok := metricSpecs[metric]
	if !ok {
		return false
	}
	for _, d := range spec.Dims {
		if d == n {
			return true
		}
	}
	return false
}
