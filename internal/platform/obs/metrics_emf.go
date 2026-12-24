package obs

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// metricDefaultLevel is the per-level default-enabled flag: the lowest level at which a metric is emitted. The 13 built metrics stay as they
// are; six are on at Minimal (the six-core set of F27 12.1, confirmed by the owner), the other seven are available but off until Standard. A name not
// listed here needs Standard. One minimum level per metric, no runtime override. The per-metric dimension table is metricSpecs (metric_dims.go).
var metricDefaultLevel = map[string]Level{
	"outbox_lag_seconds": Minimal, "outbox_unrelayed": Minimal, "db_connect_errors": Minimal,
	"dlq_depth": Minimal, "migration_dirty": Minimal, "rls_violation_total": Minimal,
	"http_5xx_rate": Standard, "http_p95_ms": Standard, "job_dead_total": Standard, "rate_limit_store_errors": Standard,
	"ratelimit_store_errors": Standard, "db_pool_in_use": Standard, "authz_cache_hit_ratio": Standard}

// DefaultEnabled reports whether the metric name is emitted at level l (an invalid level counts as DefaultLevel).
func DefaultEnabled(name string, l Level) bool {
	from, ok := metricDefaultLevel[name]
	if !ok {
		from = Standard
	}
	return l.orDefault() >= from
}

// fallbackDimKeys are the CloudWatch dimension keys for metrics outside metricSpecs (bounded enums or route templates); F00 U53 wants
// tier/ring/database for tenant metrics. Any other key whose name ends in "id" or is a tenant/actor/workspace identifier becomes an EMF property,
// everything else is dropped. The 13 built metrics use their own row of metricSpecs instead.
var fallbackDimKeys = map[string]bool{"route": true, "method": true, "statusclass": true, "tier": true, "ring": true, "database": true,
	"queue": true, "jobtype": true, "outcome": true, "result": true, "stage": true, "service": true, "operation": true, "kind": true,
	"type": true, "component": true, "provider": true, "event": true}

var reDimValue = regexp.MustCompile(`^[A-Za-z0-9_./{}:\-]{1,128}$`)
var reVersion = regexp.MustCompile(`^v[0-9]+$`)
var reIDSegment = regexp.MustCompile(`^[A-Za-z0-9_\-]*[0-9][A-Za-z0-9_\-]*$`)

func isPropertyKey(k string) bool {
	n := normKey(k)
	return strings.HasSuffix(n, "id") || strings.HasPrefix(n, "tenant") || strings.HasPrefix(n, "workspace") || n == "actor" || n == "user"
}

// dimValue bounds a dimension value: path segments holding digits (ids) collapse to {id}, anything else outside the safe set is "unknown".
func dimValue(key, v string) string {
	v = RedactString(v)
	if normKey(key) == "route" {
		seg := strings.Split(v, "/")
		for i, p := range seg {
			if reIDSegment.MatchString(p) && !reVersion.MatchString(p) {
				seg[i] = "{id}"
			}
		}
		v = strings.Join(seg, "/")
	}
	if !reDimValue.MatchString(v) {
		return "unknown"
	}
	return v
}

const (
	maxDims     = 30
	maxDimValue = 1024
)

// EMFConfig (unapproved addition) configures NewEMF. Zero values: namespace "Draqen", stdout, DefaultLevel, system clock.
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

// NewEMF (unapproved addition) returns Metrics that write one CloudWatch Embedded Metric Format line per call. Invalid names, non-finite values and
// sensitive, unlisted or reserved dimension keys are dropped; ids go to properties only, never written.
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
	if !DefaultEnabled(name, e.cfg.Level()) {
		return
	}
	if !validName(name) || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if keyHas(name, secretKeys) || isOmitKey(name) {
		return
	}
	props, keys := map[string]string{}, []string{}
	for _, d := range dims {
		if d.Key == "" || d.Key == "_aws" || d.Key == name || !validName(d.Key) || keyHas(d.Key, secretKeys) || isOmitKey(d.Key) {
			continue
		}
		n := normKey(d.Key)
		switch {
		case dimAllowed(name, n):
			if _, seen := props[d.Key]; !seen {
				keys = append(keys, d.Key)
			}
			props[d.Key] = dimValue(d.Key, d.Value)
		case isPropertyKey(d.Key) && len(props) < maxDims:
			val := RedactString(d.Value)
			if val == "" {
				val = "unknown"
			}
			props[d.Key] = val[:min(len(val), maxDimValue)]
		}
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
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '.' && r != '-' && r != ':' && r != '/' {
			return false
		}
	}
	return true
}
