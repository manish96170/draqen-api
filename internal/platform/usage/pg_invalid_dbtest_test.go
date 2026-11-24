//go:build dbtest

package usage_test

import (
	"math"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func TestInvalidRowRefusesTheWholeFlush(t *testing.T) {
	s, _, _ := newPgSink(t)
	good := row(wsA, "emails_sent", "", "counter", 1, "b")
	for name, bad := range map[string]usage.Row{
		"unknown metric": row(wsB, "nope", "", "counter", 1, "b"),
		"wrong kind":     row(wsB, "storage_bytes", "", "counter", 1, "b"),
		"negative":       row(wsB, "emails_sent", "", "counter", -1, "b"),
		"no batch":       row(wsB, "emails_sent", "", "counter", 1, ""),
		"mid month":      {Workspace: wsB, Metric: "emails_sent", Period: period.AddDate(0, 0, 1), Kind: "counter", Value: 1, Batch: "b"},
		"non utc":        {Workspace: wsB, Metric: "emails_sent", Period: period.In(time.FixedZone("x", 3600)), Kind: "counter", Value: 1, Batch: "b"},
	} {
		if err := s.Upsert(bg, []usage.Row{good, bad}); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if total(t, s, wsA, "emails_sent", "") != 0 {
		t.Fatal("a refused flush wrote the good row")
	}
}

func TestCounterSaturatesInsteadOfOverflowing(t *testing.T) {
	s, _, _ := newPgSink(t)
	for i, b := range []string{"o1", "o2"} {
		if err := s.Upsert(bg, []usage.Row{row(wsA, "export_bytes", "", "counter", math.MaxInt64-int64(i), b)}); err != nil {
			t.Fatal(err)
		}
	}
	if v := total(t, s, wsA, "export_bytes", ""); v != math.MaxInt64 {
		t.Fatalf("saturation: %d", v)
	}
}
