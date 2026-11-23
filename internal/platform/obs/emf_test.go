package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func newEMF(l Level) (Metrics, *bytes.Buffer) {
	var b bytes.Buffer
	return NewEMF(EMFConfig{Out: &b, Level: StaticLevel(l), Clock: clock.Fake(t0)}), &b
}

func TestEMFGolden(t *testing.T) {
	m, b := newEMF(Standard)
	m.Timing(context.Background(), "latency_ms", 1500*time.Microsecond, Dim{"tier", "pro"}, Dim{"ring", "a"}, Dim{"workspace_id", wsID.String()})
	want := `{"_aws":{"CloudWatchMetrics":[{"Dimensions":[["ring","tier"]],"Metrics":[{"Name":"latency_ms","Unit":"Milliseconds"}],"Namespace":"Draqen"}],` +
		`"Timestamp":1767323045006},"latency_ms":1.5,"ring":"a","tier":"pro","workspace_id":"11111111-1111-4111-8111-111111111111"}` + "\n"
	if b.String() != want {
		t.Fatalf("got  %s\nwant %s", b.String(), want)
	}
}

func TestEMFStructureValid(t *testing.T) {
	m, b := newEMF(Full)
	m.Count(context.Background(), "requests", 3, Dim{"route", "/v1/x"}, Dim{"route", "/v1/y"}, Dim{"empty", ""}, Dim{"_aws", "evil"}, Dim{"requests", "x"}, Dim{"user_id", "u"})
	var rec map[string]any
	if err := json.Unmarshal(b.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	dirs := rec["_aws"].(map[string]any)["CloudWatchMetrics"].([]any)[0].(map[string]any)
	dims := dirs["Dimensions"].([]any)[0].([]any)
	if len(dims) != 2 || dims[0] != "empty" || dims[1] != "route" {
		t.Fatalf("dimensions: %v", dims)
	}
	for _, d := range dims {
		if _, ok := rec[d.(string)].(string); !ok {
			t.Errorf("dimension %v has no value property", d)
		}
	}
	if rec["route"] != "/v1/y" || rec["empty"] != "unknown" || rec["requests"] != float64(3) || rec["user_id"] != "u" {
		t.Fatalf("record: %v", rec)
	}
}

func TestEMFLevels(t *testing.T) {
	for _, tc := range []struct {
		lvl         Level
		name        string
		wantEmitted bool
	}{{Minimal, "requests", false}, {Minimal, "rls_violation_total", true}, {Minimal, "outbox_lag_seconds", true}, {Standard, "requests", true},
		{Level(7), "requests", true}, {Level(-3), "requests", true}} {
		m, b := newEMF(tc.lvl)
		m.Count(context.Background(), tc.name, 1)
		if (b.Len() > 0) != tc.wantEmitted {
			t.Errorf("level %v metric %s: emitted=%v", tc.lvl, tc.name, b.Len() > 0)
		}
	}
}

func TestEMFRejectsInvalid(t *testing.T) {
	m, b := newEMF(Full)
	for _, name := range []string{"", "bad name", "a\nb", `a"b`, strings.Repeat("a", 300)} {
		m.Count(context.Background(), name, 1)
	}
	m.Count(context.Background(), "ok", math.NaN())
	m.Count(context.Background(), "ok", math.Inf(1))
	if b.Len() != 0 {
		t.Fatalf("invalid input written: %s", b.String())
	}
}

func TestEMFRedactsDimensionValues(t *testing.T) {
	m, b := newEMF(Full)
	m.Count(context.Background(), "x", 1, Dim{"who", "ann@example.com"}, Dim{"url", "postgres://u:pw0rd@h/x"})
	if strings.Contains(b.String(), "example.com") || strings.Contains(b.String(), "pw0rd") {
		t.Fatalf("leak: %s", b.String())
	}
}

func TestEMFZeroConfigAndLimits(t *testing.T) {
	if NewEMF(EMFConfig{}) == nil {
		t.Fatal("nil")
	}
	m, b := newEMF(Full)
	var d []Dim
	for i := 0; i < 40; i++ {
		d = append(d, Dim{Key: "d" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Value: strings.Repeat("v", 2000)})
	}
	m.Count(context.Background(), "x", 1, d...)
	var rec map[string]any
	_ = json.Unmarshal(b.Bytes(), &rec)
	dims := rec["_aws"].(map[string]any)["CloudWatchMetrics"].([]any)[0].(map[string]any)["Dimensions"].([]any)[0].([]any)
	if len(dims) != maxDims || len(rec["daaa"[:2]+"a"].(string)) > maxDimValue {
		t.Fatalf("limits: %d dims", len(dims))
	}
}
