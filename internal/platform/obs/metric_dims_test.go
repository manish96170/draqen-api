package obs

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"
)

// docTable is the confirmed table of docs lane A DECISIONS (Dec 17 2026, M03, extended Dec 24 2026 by QA-11; the docs table is extended by the companion docs PR), one row per metric: unit, allowed dimensions, cardinality bound.
var docTable = map[string]MetricSpec{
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

var docLevel = map[string]Level{"outbox_lag_seconds": Minimal, "outbox_unrelayed": Minimal, "db_connect_errors": Minimal, "dlq_depth": Minimal,
	"rls_violation_total": Minimal, "migration_dirty": Minimal, "http_5xx_rate": Standard, "http_p95_ms": Standard, "job_dead_total": Standard,
	"rate_limit_store_errors": Standard, "ratelimit_store_errors": Standard, "db_pool_in_use": Standard, "authz_cache_hit_ratio": Standard}

var core13 = docLevel

func TestMetricSpecsEqualDocTable(t *testing.T) {
	if len(metricSpecs) != len(docTable) || len(metricDefaultLevel) != len(core13) {
		t.Fatalf("rows: specs %d, doc %d, levels %d", len(metricSpecs), len(docTable), len(metricDefaultLevel))
	}
	for name, want := range docTable {
		got, ok := metricSpecs[name]
		if !ok {
			t.Errorf("%s: missing from metricSpecs", name)
			continue
		}
		if want, ok := docLevel[name]; ok {
			if lvl, ok := metricDefaultLevel[name]; !ok || lvl != want {
				t.Errorf("%s: default level %v want %v", name, lvl, want)
			}
		} else if _, ok := metricDefaultLevel[name]; ok {
			t.Errorf("%s: extra row must stay at the default minimum level Standard", name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v want %+v", name, got, want)
		}
	}
}

func emitDims(t *testing.T, name string, timing bool, dims ...Dim) (dimKeys []string, unit string) {
	t.Helper()
	m, b := newEMF(Full)
	if timing {
		m.Timing(context.Background(), name, time.Millisecond, dims...)
	} else {
		m.Count(context.Background(), name, 1, dims...)
	}
	var rec struct {
		AWS struct {
			CW []struct {
				Dimensions [][]string
				Metrics    []struct{ Name, Unit string }
			} `json:"CloudWatchMetrics"`
		} `json:"_aws"`
	}
	if err := json.Unmarshal(b.Bytes(), &rec); err != nil {
		t.Fatalf("%s: %v (%q)", name, err, b.String())
	}
	d := rec.AWS.CW[0]
	return d.Dimensions[0], d.Metrics[0].Unit
}

func TestEmitOnlyOwnDimensionsAndUnit(t *testing.T) {
	all := []Dim{{"route", "/v1/x"}, {"method", "GET"}, {"queue", "q"}, {"service", "api"}, {"tier", "pro"}, {"outcome", "ok"}, {"user_id", "u"}, {"operation", "o"}, {"status", "200"}, {"consumer", "c"}, {"code", "x"}, {"kind", "ip"}, {"reason", "gap"}, {"result", "on"}}
	for name, spec := range docTable {
		timing := spec.Unit == "Milliseconds"
		keys, unit := emitDims(t, name, timing, all...)
		want := append([]string(nil), spec.Dims...)
		sort.Strings(want)
		if len(keys) != len(want) || (len(want) > 0 && !reflect.DeepEqual(keys, want)) {
			t.Errorf("%s: dimensions %v want %v", name, keys, want)
		}
		if unit != spec.Unit {
			t.Errorf("%s: unit %s want %s", name, unit, spec.Unit)
		}
	}
}

func TestUnknownMetricIsDimensionless(t *testing.T) {
	for _, tc := range []struct {
		name   string
		timing bool
	}{{"http.request_duration", true}, {"queue_reap_errors_total", false}, {"usage_flush_rows", false}, {"SyncAllocMs", true}, {"made_up_metric", true}} {
		keys, _ := emitDims(t, tc.name, tc.timing, Dim{"operation", "o"}, Dim{"method", "GET"}, Dim{"queue", "q"}, Dim{"tier", "pro"})
		if len(keys) != 0 {
			t.Errorf("%s: dimensions %v want none", tc.name, keys)
		}
	}
}

func TestDroppedDimensionNotWidenedToProperty(t *testing.T) {
	m, b := newEMF(Full)
	m.Count(context.Background(), "dlq_depth", 2, Dim{"queue", "q1"}, Dim{"route", "/v1/a"})
	var rec map[string]any
	if err := json.Unmarshal(b.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if _, ok := rec["route"]; ok || rec["queue"] != "q1" {
		t.Fatalf("record: %v", rec)
	}
}
