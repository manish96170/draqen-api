package customers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestParseTableRules(t *testing.T) {
	ok, err := ParseTable("USD", nums("EUR", "0.92", "JPY", "150"), nil, today)
	if err != nil || ok.AsOf != "2026-12-24" || len(ok.Rates) != 2 {
		t.Fatalf("%+v %v", ok, err)
	}
	for name, c := range map[string]struct {
		base  string
		rates map[string]json.Number
		asOf  *string
		want  string
	}{
		"unknown base":   {"XXQ", nums("EUR", "1"), nil, "base:unknown_currency"},
		"lower base":     {"usd", nums("EUR", "1"), nil, "base:unknown_currency"},
		"unknown code":   {"USD", nums("QQQ", "1"), nil, "rates.QQQ:unknown_currency"},
		"lower code":     {"USD", nums("eur", "1"), nil, "rates.eur:unknown_currency"},
		"base in rates":  {"USD", nums("USD", "1"), nil, "rates.USD:base_in_rates"},
		"zero":           {"USD", nums("EUR", "0"), nil, "rates.EUR:invalid_rate"},
		"negative":       {"USD", nums("EUR", "-1"), nil, "rates.EUR:invalid_rate"},
		"nine decimals":  {"USD", nums("EUR", "0.123456789"), nil, "rates.EUR:invalid_rate"},
		"exponent":       {"USD", nums("EUR", "1e2"), nil, "rates.EUR:invalid_rate"},
		"bad date":       {"USD", nums("EUR", "1"), p("2026-13-40"), "as_of:invalid_as_of"},
		"date with time": {"USD", nums("EUR", "1"), p("2026-11-01T00:00:00Z"), "as_of:invalid_as_of"},
	} {
		_, err := ParseTable(c.base, c.rates, c.asOf, today)
		got := codesOf(t, err)
		if !strings.Contains(strings.Join(got, ","), c.want) {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}

func TestParseTableCap170(t *testing.T) {
	rates := map[string]json.Number{}
	n := 0
	for a := 'A'; a <= 'Z' && len(rates) < 171; a++ {
		for b := 'A'; b <= 'Z' && len(rates) < 171; b++ {
			for c := 'A'; c <= 'Z' && len(rates) < 171; c++ {
				if code := string([]rune{a, b, c}); KnownCurrency(code) && code != "USD" {
					rates[code] = "1.5"
					n++
				}
			}
		}
	}
	if len(rates) != 171 {
		t.Fatalf("only %d known codes", len(rates))
	}
	if _, err := ParseTable("USD", rates, nil, today); err == nil || !strings.Contains(strings.Join(codesOf(t, err), ","), "rates:too_many_rates") {
		t.Fatalf("171 accepted: %v", err)
	}
	for c := range rates {
		delete(rates, c)
		break
	}
	if _, err := ParseTable("USD", rates, nil, today); err != nil {
		t.Fatalf("170 refused: %v", err)
	}
}

func TestStaleAfter90Days(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 59, 0, 0, time.UTC)
	for as, want := range map[string]bool{"2026-12-24": false, "2026-09-25": false, "2026-09-24": true, "2026-09-23": true, "2025-01-01": true, "2026-12-30": false} {
		if got := (Table{Base: "USD", AsOf: as}).Stale(now); got != want {
			t.Errorf("as_of %s: %v, want %v", as, got, want)
		}
	}
	if (Table{Base: "USD"}).Stale(now) {
		t.Error("no as_of is not stale")
	}
}

func TestFXSettingRoundTrip(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"EUR": "0.92", "JPY": "150.5"}, "2026-11-01")
	raw, err := MarshalFXSetting(tb)
	if err != nil || string(raw) != `{"v":1,"base":"USD","rates":{"EUR":0.92,"JPY":150.5},"as_of":"2026-11-01"}` {
		t.Fatalf("%s %v", raw, err)
	}
	back, err := ParseFXSetting(raw)
	if err != nil || back.Version() != tb.Version() {
		t.Fatalf("%+v %v", back, err)
	}
	for _, bad := range []string{`{"v":2,"base":"USD","rates":{}}`, `{"v":1,"base":"USD","rates":{"EUR":0}}`, `{"v":1,"base":"QQQ","rates":{}}`, `nope`} {
		if _, err := ParseFXSetting([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	empty, err := ParseFXSetting([]byte(`{"v":1,"base":"USD","rates":{}}`))
	if err != nil || empty.AsOf != "" {
		t.Fatalf("%+v %v", empty, err)
	}
}

func codesOf(t *testing.T, err error) []string {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Status != 422 {
		t.Fatalf("not a 422: %v", err)
	}
	var out []string
	for _, f := range ae.Fields {
		out = append(out, f.Path+":"+f.Code)
	}
	return out
}
