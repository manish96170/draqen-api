package customers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func nums(kv ...string) map[string]json.Number {
	m := map[string]json.Number{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = json.Number(kv[i+1])
	}
	return m
}

// Version vectors: the canonical form is fixed forever (RULE-57); changing it changes every stored fx_version and re-runs every rebase.
func TestVersionVectors(t *testing.T) {
	a := mustTable(t, "USD", map[string]string{"EUR": "0.92", "JPY": "150.5"}, "2026-11-01")
	if got := a.Canonical(); got != `{"as_of":"2026-11-01","base":"USD","rates":{"EUR":0.92,"JPY":150.5}}` {
		t.Fatalf("canonical: %s", got)
	}
	vec := map[string]string{}
	vec["empty"] = Table{Base: "USD", AsOf: ""}.Canonical()
	if vec["empty"] != `{"as_of":"","base":"USD","rates":{}}` {
		t.Fatalf("empty: %s", vec["empty"])
	}
}

func TestVersionPinnedHash(t *testing.T) {
	a := mustTable(t, "USD", map[string]string{"EUR": "0.92", "JPY": "150.5"}, "2026-11-01")
	const want = "cc0545ed8f74" // sha256 of the canonical JSON, checked outside Go (shasum -a 256)
	if got := a.Version(); got != want {
		t.Fatalf("version %s", got)
	}
}

func TestVersionIsStableUnderOrderAndRepresentation(t *testing.T) {
	a, err := ParseTable("USD", nums("EUR", "0.92", "JPY", "150.50", "GBP", "0.79"), p("2026-11-01"), today)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseTable("USD", nums("GBP", "0.790", "JPY", "150.5", "EUR", "0.9200"), p("2026-11-01"), today)
	if err != nil {
		t.Fatal(err)
	}
	if a.Version() != b.Version() || a.Canonical() != b.Canonical() {
		t.Fatalf("%s vs %s", a.Canonical(), b.Canonical())
	}
	for name, other := range map[string]Table{
		"rate":  mustTable(t, "USD", map[string]string{"EUR": "0.93", "JPY": "150.5", "GBP": "0.79"}, "2026-11-01"),
		"as_of": mustTable(t, "USD", map[string]string{"EUR": "0.92", "JPY": "150.5", "GBP": "0.79"}, "2026-11-02"),
		"base":  mustTable(t, "EUR", map[string]string{"USD": "0.92", "JPY": "150.5", "GBP": "0.79"}, "2026-11-01"),
		"drop":  mustTable(t, "USD", map[string]string{"EUR": "0.92", "JPY": "150.5"}, "2026-11-01"),
	} {
		if other.Version() == a.Version() {
			t.Errorf("%s change keeps the version", name)
		}
	}
	if len(a.Version()) != 12 || strings.Trim(a.Version(), "0123456789abcdef") != "" {
		t.Fatalf("not 12 lower hex: %q", a.Version())
	}
}
