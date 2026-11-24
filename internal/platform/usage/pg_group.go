package usage

import (
	"crypto/sha256"
	"encoding/binary"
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

// hashRows hashes a canonical, injective encoding: the row count, then every field of every row (all of them, in sort order) as an
// 8 byte length followed by its bytes, so no delimiter inside a dimension can make two different row sets collide.
func hashRows(rs []Row) []byte {
	h := sha256.New()
	field := func(s string) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	field(strconv.Itoa(len(rs)))
	for _, r := range rs {
		field(r.Workspace.String())
		field(r.Metric)
		field(r.Period.Format("2006-01-02"))
		field(r.Dimension)
		field(r.Kind)
		field(strconv.FormatInt(r.Value, 10))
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
