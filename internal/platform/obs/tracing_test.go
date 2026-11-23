package obs

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type recTracer struct {
	noop.Tracer
	names []string
	attrs []attribute.KeyValue
}

func (r *recTracer) Start(ctx context.Context, name string, o ...trace.SpanStartOption) (context.Context, trace.Span) {
	r.names = append(r.names, name)
	cfg := trace.NewSpanStartConfig(o...)
	r.attrs = append(r.attrs, cfg.Attributes()...)
	return noop.NewTracerProvider().Tracer("").Start(ctx, name, o...)
}

type recProvider struct {
	noop.TracerProvider
	t *recTracer
}

func (p recProvider) Tracer(string, ...trace.TracerOption) trace.Tracer { return p.t }

func withLevel(t *testing.T, l Level) {
	Configure(Config{Level: StaticLevel(l)})
	t.Cleanup(func() { Configure(Config{}); SetTracerProvider(nil) })
}

func TestSpanNoopBelowFull(t *testing.T) {
	rt := &recTracer{}
	SetTracerProvider(recProvider{t: rt})
	for _, l := range []Level{Minimal, Standard, Level(9)} {
		withLevel(t, l)
		SetTracerProvider(recProvider{t: rt})
		ctx, end := Span(context.Background(), "x", attribute.String("k", "v"))
		end(errors.New("e"))
		if ctx != context.Background() || len(rt.names) != 0 {
			t.Fatalf("level %v created a span", l)
		}
	}
}

func TestSpanAtFullRedactsAttrsAndErrorText(t *testing.T) {
	rt := &recTracer{}
	withLevel(t, Full)
	SetTracerProvider(recProvider{t: rt})
	_, end := Span(context.Background(), "db.tx", attribute.String("url", "postgres://u:pw0rd@h/x"), attribute.Int("n", 1))
	end(errors.New("password=pw0rd"))
	if len(rt.names) != 1 || rt.names[0] != "db.tx" || len(rt.attrs) != 2 || rt.attrs[0].Value.AsString() == "postgres://u:pw0rd@h/x" {
		t.Fatalf("span: %v %v", rt.names, rt.attrs)
	}
}

func TestSpanFullWithoutProviderIsNoop(t *testing.T) {
	withLevel(t, Full)
	ctx, end := Span(context.Background(), "x")
	end(nil)
	if ctx != context.Background() {
		t.Fatal("no provider must not start spans")
	}
}

func BenchmarkSpanBelowFull(b *testing.B) {
	Configure(Config{Level: StaticLevel(Standard)})
	SetTracerProvider(noop.NewTracerProvider())
	defer Configure(Config{})
	defer SetTracerProvider(nil)
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, end := Span(ctx, "http.request", attribute.String("route", "/x"), attribute.Int("n", i))
		end(nil)
	}
}

func TestSpanBelowFullAllocatesNothing(t *testing.T) {
	Configure(Config{Level: StaticLevel(Standard)})
	SetTracerProvider(noop.NewTracerProvider())
	defer Configure(Config{})
	defer SetTracerProvider(nil)
	ctx, err := context.Background(), errors.New("e")
	n := testing.AllocsPerRun(1000, func() {
		_, end := Span(ctx, "http.request", attribute.String("route", "/x"), attribute.Int("n", 7))
		end(err)
	})
	if n != 0 {
		t.Fatalf("allocs per run = %v, want 0", n)
	}
}
