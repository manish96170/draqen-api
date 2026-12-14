package obs

import (
	"bytes"
	"errors"
	"testing"
)

func TestOptionValidation(t *testing.T) {
	var b bytes.Buffer
	env := func(string) string { return "" }
	ok := []Option{WithWriter(&b), WithGetenv(env), WithStage("dev")}
	bad := map[string]Option{"WithLevel": WithLevel(Level(99)), "WithLevelFunc": WithLevelFunc(nil), "WithWriter": WithWriter(nil),
		"WithClock": WithClock(nil), "WithService": WithService(""), "WithStage": WithStage("Custom"), "WithRelease": WithRelease(""),
		"WithTracerProvider": WithTracerProvider(nil), "WithGetenv": WithGetenv(nil)}
	for name, o := range bad {
		_, err := New(append(append([]Option{}, ok...), o)...)
		var oe *OptionError
		if !errors.As(err, &oe) || oe.Option != name {
			t.Errorf("%s: err %v", name, err)
		}
	}
	for _, st := range []string{"", "prod/x", "dev "} {
		if _, err := New(WithWriter(&b), WithGetenv(env), WithStage(st)); err == nil {
			t.Errorf("stage %q accepted", st)
		}
	}
	if _, err := New(WithWriter(&b), WithGetenv(env)); err == nil {
		t.Error("missing stage accepted")
	}
	o, err := New(ok...)
	if err != nil || o.cfg.Level() != Minimal || o.OTelEnabled() {
		t.Fatalf("defaults: %v", err)
	}
}
