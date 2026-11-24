package usage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
)

type wsGroup struct {
	ws    uuid.UUID
	batch string
	rows  []Row
}

// group validates every row first (one bad row must not leave a half-applied flush) and splits them per workspace in primary-key order.
func group(rows []Row) ([]wsGroup, error) {
	rs := append([]Row(nil), rows...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].less(rs[j]) })
	var out []wsGroup
	for _, r := range rs {
		if err := check(r); err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && out[n-1].ws == r.Workspace {
			if out[n-1].batch != r.Batch {
				return nil, errors.New("usage: one workspace in two batches")
			}
			out[n-1].rows = append(out[n-1].rows, r)
			continue
		}
		out = append(out, wsGroup{r.Workspace, r.Batch, []Row{r}})
	}
	return out, nil
}

func check(r Row) error {
	kind, ok := metricKinds[r.Metric]
	switch {
	case r.Workspace == uuid.Nil || !ok || r.Value < 0 || r.Batch == "" || len(r.Batch) > maxBatchLen:
		return errors.New("usage: invalid row (workspace, metric, negative value or missing batch)")
	case r.Kind != kindOf(kind):
		return fmt.Errorf("usage: metric %s is a %s, row says %s", r.Metric, kindOf(kind), r.Kind)
	case r.Period.Location() != time.UTC || r.Period.Day() != 1 || !r.Period.Equal(r.Period.Truncate(24*time.Hour)):
		return errors.New("usage: period must be the first day of a month at UTC midnight")
	}
	return nil
}

func hashRows(rs []Row) []byte {
	h := sha256.New()
	for _, r := range rs {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s|", r.Metric, r.Period.Format("2006-01-02"), r.Dimension, r.Kind, strconv.FormatInt(r.Value, 10))
	}
	return h.Sum(nil)
}

// MetricKinds returns a copy of the metric allow-list (true = gauge); a test compares it with the usage_counters CHECK constraint.
func MetricKinds() map[string]bool {
	out := make(map[string]bool, len(metricKinds))
	for k, v := range metricKinds {
		out[k] = v
	}
	return out
}
