package obs

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
)

func TestOTelOffByDefault(t *testing.T) {
	rt := &recTracer{}
	var b bytes.Buffer
	o := newObs(t, &b, WithLevel(Full), WithTracerProvider(recProvider{t: rt}))
	if o.OTelEnabled() {
		t.Fatal("OTel must be off by default even with a provider injected")
	}
	Configure(o.cfg)
	t.Cleanup(func() { Configure(Config{}); SetTracerProvider(nil) })
	_, _, err := Init(WithStage("dev"), WithWriter(&b), WithLevel(Full), WithTracerProvider(recProvider{t: rt}), WithGetenv(func(string) string { return "" }))
	if err != nil {
		t.Fatal(err)
	}
	_, end := Span(context.Background(), "x")
	end(nil)
	if len(rt.names) != 0 {
		t.Fatalf("spans created while off: %v", rt.names)
	}
}

func TestOTelNoAllocsWhenOff(t *testing.T) {
	var b bytes.Buffer
	if _, _, err := Init(WithStage("dev"), WithWriter(&b), WithLevel(Full), WithGetenv(func(string) string { return "" })); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Configure(Config{}) })
	ctx := context.Background()
	kv := attribute.String("k", "v")
	if n := testing.AllocsPerRun(100, func() { _, end := Span(ctx, "x", kv); end(nil) }); n != 0 {
		t.Fatalf("allocs %v", n)
	}
}

func TestOTelEnabledByEnvOrOption(t *testing.T) {
	rt := &recTracer{}
	var b bytes.Buffer
	on := func(k string) string {
		if k == "OBS_OTEL" {
			return "1"
		}
		return ""
	}
	o := newObs(t, &b, WithGetenv(on), WithTracerProvider(recProvider{t: rt}))
	if !o.OTelEnabled() {
		t.Fatal("OBS_OTEL=1 with a provider enables tracing")
	}
	if newObs(t, &b, WithGetenv(on), WithOTel(false), WithTracerProvider(recProvider{t: rt})).OTelEnabled() {
		t.Fatal("WithOTel(false) wins over env")
	}
	b.Reset()
	if newObs(t, &b, WithOTel(true)).OTelEnabled() || !strings.Contains(b.String(), "no_provider") {
		t.Fatalf("enabled without a provider must stay off and warn: %s", b.String())
	}
	_, _, err := Init(WithStage("dev"), WithWriter(&b), WithLevel(Full), WithOTel(true), WithTracerProvider(recProvider{t: rt}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Configure(Config{}); SetTracerProvider(nil) })
	_, end := Span(context.Background(), "http x")
	end(nil)
	if len(rt.names) != 1 {
		t.Fatalf("spans %v", rt.names)
	}
}
