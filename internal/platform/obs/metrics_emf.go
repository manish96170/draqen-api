package obs

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// coreMetrics are emitted at every level (F00 section 12 "Core metrics"); everything else needs Standard or Full.
var coreMetrics = map[string]bool{"http_5xx_rate": true, "http_p95_ms": true, "outbox_lag_seconds": true, "outbox_unrelayed": true,
	"dlq_depth": true, "job_dead_total": true, "rate_limit_store_errors": true, "ratelimit_store_errors": true, "db_pool_in_use": true,
	"db_connect_errors": true, "rls_violation_total": true, "migration_dirty": true, "authz_cache_hit_ratio": true}

// propertyOnly dimension keys have unbounded cardinality: they are written as EMF properties, never as CloudWatch dimensions.
var propertyOnly = map[string]bool{"workspace_id": true, "user_id": true, "request_id": true, "trace_id": true, "chain_id": true, "job_id": true}

const (
	maxDims     = 30
	maxDimValue = 1024
)

// EMFConfig configures NewEMF. Zero values: namespace "Draqen", stdout, DefaultLevel, system clock.
type EMFConfig struct {
	Namespace string
	Out       io.Writer
	Level     func() Level
	Clock     clock.Clock
}

type emf struct {
	cfg EMFConfig
	mu  sync.Mutex
}

// NewEMF returns Metrics that write one CloudWatch Embedded Metric Format line per call. Invalid names, non-finite values and
// reserved dimension keys are dropped, never written.
func NewEMF(cfg EMFConfig) Metrics {
	if cfg.Namespace == "" {
		cfg.Namespace = "Draqen"
	}
	if cfg.Out == nil {
		cfg.Out = os.Stdout
	}
	if cfg.Level == nil {
		cfg.Level = CurrentLevel
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	return &emf{cfg: cfg}
}

func (e *emf) Count(ctx context.Context, name string, v float64, dims ...Dim) {
	e.emit(ctx, name, "Count", v, dims)
}

func (e *emf) Timing(ctx context.Context, name string, d time.Duration, dims ...Dim) {
	e.emit(ctx, name, "Milliseconds", float64(d)/float64(time.Millisecond), dims)
}

func (e *emf) emit(_ context.Context, name, unit string, v float64, dims []Dim) {
	if !coreMetrics[name] && e.cfg.Level().orDefault() < Standard {
		return
	}
	if !validName(name) || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	props, keys := map[string]string{}, []string{}
	for _, d := range dims {
		if d.Key == "" || d.Key == "_aws" || d.Key == name || !validName(d.Key) {
			continue
		}
		val := RedactString(d.Value)
		if val == "" {
			val = "unknown"
		}
		if len(val) > maxDimValue {
			val = val[:maxDimValue]
		}
		if _, seen := props[d.Key]; !seen && !propertyOnly[d.Key] {
			keys = append(keys, d.Key)
		}
		props[d.Key] = val
	}
	sort.Strings(keys)
	if len(keys) > maxDims {
		keys = keys[:maxDims]
	}
	rec := map[string]any{name: v}
	for k, val := range props {
		rec[k] = val
	}
	rec["_aws"] = map[string]any{"Timestamp": e.cfg.Clock.Now().UnixMilli(), "CloudWatchMetrics": []any{map[string]any{
		"Namespace": e.cfg.Namespace, "Dimensions": [][]string{keys}, "Metrics": []any{map[string]string{"Name": name, "Unit": unit}}}}}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, _ = e.cfg.Out.Write(append(line, '\n'))
}

func validName(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-' || r == ':' || r == '/') {
			return false
		}
	}
	return true
}
