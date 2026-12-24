package obs

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"
)

// docTable is the confirmed table of docs lane A DECISIONS (Dec 17 2026, M03), one row per metric: unit, allowed dimensions, cardinality bound.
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
}

var docLevel = map[string]Level{"outbox_lag_seconds": Minimal, "outbox_unrelayed": Minimal, "db_connect_errors": Minimal, "dlq_depth": Minimal,
	"rls_violation_total": Minimal, "migration_dirty": Minimal, "http_5xx_rate": Standard, "http_p95_ms": Standard, "job_dead_total": Standard,
	"rate_limit_store_errors": Standard, "ratelimit_store_errors": Standard, "db_pool_in_use": Standard, "authz_cache_hit_ratio": Standard}

func TestMetricSpecsEqualDocTable(t *testing.T) {
	if len(metricSpecs) != len(docTable) || len(metricDefaultLevel) != len(docTable) {
		t.Fatalf("rows: specs %d, doc %d, levels %d", len(metricSpecs), len(docTable), len(metricDefaultLevel))
	}
	for name, want := range docTable {
		got, ok := metricSpecs[name]
		if !ok {
			t.Errorf("%s: missing from metricSpecs", name)
			continue
		}
		if lvl, ok := metricDefaultLevel[name]; !ok || lvl != docLevel[name] {
			t.Errorf("%s: default level %v want %v", name, lvl, docLevel[name])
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
	all := []Dim{{"route", "/v1/x"}, {"method", "GET"}, {"queue", "q"}, {"service", "api"}, {"tier", "pro"}, {"outcome", "ok"}, {"user_id", "u"}}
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
	}{{"http.requests", false}, {"made_up_metric", true}} {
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
