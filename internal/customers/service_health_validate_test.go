package customers

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func okInput() HealthConfigInput {
	return HealthConfigInput{IsEnabled: true, WindowDays: 90, Bands: HealthBandsInput{HealthyMin: 70, WatchMin: 40},
		Weights: map[string]json.Number{"open_escalations": "0.30", "sla_breaches": "0.30", "csat": "0.25", "ticket_volume_trend": "0.15"}}
}

func TestHealthConfigValidation(t *testing.T) {
	w := func(m map[string]json.Number) HealthConfigInput { i := okInput(); i.Weights = m; return i }
	str := func(s string) *string { return &s }
	bad := map[string]HealthConfigInput{}
	set := func(name string, f func(*HealthConfigInput)) { i := okInput(); f(&i); bad[name] = i }
	set("window low", func(i *HealthConfigInput) { i.WindowDays = 6 })
	set("window high", func(i *HealthConfigInput) { i.WindowDays = 366 })
	set("equal bands", func(i *HealthConfigInput) { i.Bands = HealthBandsInput{HealthyMin: 70, WatchMin: 70} })
	set("healthy over 100", func(i *HealthConfigInput) { i.Bands.HealthyMin = 101 })
	set("negative watch", func(i *HealthConfigInput) { i.Bands.WatchMin = -1 })
	set("sum high", func(i *HealthConfigInput) { i.Weights["csat"] = "0.252" })
	set("sum low", func(i *HealthConfigInput) { i.Weights["csat"] = "0.2" })
	set("negative weight", func(i *HealthConfigInput) { i.Weights["csat"] = "-0.1" })
	set("weight over one", func(i *HealthConfigInput) { i.Weights["csat"] = "1.5" })
	set("weight text", func(i *HealthConfigInput) { i.Weights["csat"] = "NaN" })
	set("missing weight", func(i *HealthConfigInput) { delete(i.Weights, "csat") })
	set("unknown weight", func(i *HealthConfigInput) { i.Weights["usage"] = "0" })
	set("bad cron", func(i *HealthConfigInput) { i.RecomputeCron = str("61 * * * *") })
	set("params zero", func(i *HealthConfigInput) {
		i.SignalParams = json.RawMessage(`{"v":1,"open_escalations":{"bad_at":0}}`)
	})
	set("params unknown key", func(i *HealthConfigInput) { i.SignalParams = json.RawMessage(`{"v":1,"usage":{"bad_at":1}}`) })
	set("params unknown field", func(i *HealthConfigInput) { i.SignalParams = json.RawMessage(`{"csat":{"bad_at":1}}`) })
	set("params min fraction", func(i *HealthConfigInput) { i.SignalParams = json.RawMessage(`{"csat":{"min_responses":2.5}}`) })
	for name, in := range bad {
		if _, err := validateHealthInput(in); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := validateHealthInput(w(map[string]json.Number{"open_escalations": "0.3005", "sla_breaches": "0.3", "csat": "0.25", "ticket_volume_trend": "0.15"})); err != nil {
		t.Errorf("sum within tolerance refused: %v", err)
	}
	if _, err := validateHealthInput(okInput()); err != nil {
		t.Errorf("defaults refused: %v", err)
	}
	if c := errCode(mustErr(validateHealthInput(w(map[string]json.Number{"open_escalations": "0.5", "sla_breaches": "0.3", "csat": "0.25", "ticket_volume_trend": "0.15"})))); c != "weights_sum" {
		t.Errorf("code %q", c)
	}
}

func mustErr(_ healthDraft, err error) error { return err }

func TestHealthCron(t *testing.T) {
	for s, want := range map[string]bool{"0 3 * * *": true, "*/15 0-6 1,15 * 1-5": true, "61 * * * *": false, "* * * *": false, "@daily": false, "0 24 * * *": false, "a b c d e": false, "0 3 * * * *": false, "5/10 * * * *": true, "*/0 * * * *": false} {
		if validCron(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
}

func errCode(err error) string {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return ""
	}
	if len(ae.Fields) > 0 {
		return ae.Fields[0].Code
	}
	return string(ae.Code)
}

func TestHealthNumbersAreExactAndExponentsAccepted(t *testing.T) {
	ok := okInput()
	ok.Weights = map[string]json.Number{"open_escalations": "0.3000001", "sla_breaches": "0.2999999", "csat": "2.5e-1", "ticket_volume_trend": "0.15"}
	if _, err := validateHealthInput(ok); err != nil {
		t.Errorf("seven decimals / exponent refused: %v", err)
	}
	ok.SignalParams = json.RawMessage(`{"open_escalations":{"bad_at":2.5e0},"sla_breaches":{"bad_at":10.0000001},"ticket_volume_trend":{"bad_at":1000}}`)
	if _, err := validateHealthInput(ok); err != nil {
		t.Errorf("params refused: %v", err)
	}
	for _, w := range []json.Number{"1e99", "0.1234567890123", "1e-13", "-0.1", "0x1", "1/2", ".5", "1."} {
		bad := okInput()
		bad.Weights["csat"] = w
		if _, err := validateHealthInput(bad); err == nil {
			t.Errorf("%q accepted", w)
		}
	}
}

func TestHealthExponentLeadingZerosAndHugeExponentsBounded(t *testing.T) {
	good := okInput()
	good.SignalParams = json.RawMessage(`{"open_escalations":{"bad_at":1e-012},"sla_breaches":{"bad_at":1E+0003}}`)
	if _, err := validateHealthInput(good); err != nil {
		t.Errorf("leading zeros in the exponent refused: %v", err)
	}
	for _, n := range []string{"1e1000000", "1e-1000000", "1e0031", "1e-031", "1" + strings.Repeat("0", 70)} {
		bad := okInput()
		bad.Weights["csat"] = json.Number(n)
		if _, err := validateHealthInput(bad); err == nil {
			t.Errorf("%.20s accepted", n)
		}
	}
}

func TestHealthQuotedNumbersAreRefused(t *testing.T) {
	bad := okInput()
	bad.Weights["csat"] = json.Number(`"0.25"`)
	if _, err := validateHealthInput(bad); err == nil {
		t.Error("quoted weight accepted")
	}
	in := okInput()
	in.SignalParams = json.RawMessage(`{"open_escalations":{"bad_at":"2.5"}}`)
	if _, err := validateHealthInput(in); err == nil {
		t.Error("quoted bad_at accepted")
	}
	var body HealthConfigInput
	if err := decodeHealthInput([]byte(`{"is_enabled":true,"window_days":90,"weights":{"open_escalations":"0.3","sla_breaches":0.3,"csat":0.25,"ticket_volume_trend":0.15},"bands":{"healthy_min":70,"watch_min":40}}`), &body); err == nil {
		t.Error("quoted weight in a body accepted by the decoder")
	}
}
