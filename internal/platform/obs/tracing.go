package obs

import (
	"context"
	"fmt"
	"sync/atomic"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "draqen/platform"

var provider atomic.Pointer[trace.TracerProvider]

// SetTracerProvider installs the provider Span uses at Full (bootstrap passes the ADOT/OTel SDK provider). With none installed Span is a
// no-op at every level; the package never reads a global provider so that it pulls in no SDK.
func SetTracerProvider(tp trace.TracerProvider) {
	if tp == nil {
		provider.Store(nil)
		return
	}
	provider.Store(&tp)
}

func noopEnd(error) {}

// Span starts an OTel span from the global tracer provider. Below Full it returns ctx unchanged and a shared no-op end function and
// allocates nothing. The end function records the error type only (never its text, which may carry a secret) and ends the span.
// X-Ray sampling (5 % at Standard, 100 % of errors) is the ADOT collector's job, not this function's.
func Span(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, func(err error)) {
	tp := provider.Load()
	if tp == nil || CurrentLevel() < Full {
		return ctx, noopEnd
	}
	kv := sanitizeSpanAttrs(attrs)
	name = RedactString(name)
	ctx, sp := (*tp).Tracer(tracerName).Start(ctx, name, trace.WithAttributes(kv...))
	return ctx, func(err error) {
		if err != nil {
			sp.SetStatus(codes.Error, "error")
			sp.SetAttributes(attribute.String("error.type", fmt.Sprintf("%T", err)))
		}
		sp.End()
	}
}

func sanitizeSpanAttrs(attrs []attribute.KeyValue) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(attrs))
	for _, a := range attrs {
		k := string(a.Key)
		switch {
		case keyHas(k, secretKeys):
			out = append(out, attribute.String(k, redacted))
		case isOmitKey(k):
			out = append(out, attribute.String(k, omitted))
		case a.Value.Type() == attribute.STRING:
			out = append(out, attribute.String(k, spanString(k, a.Value.AsString())))
		case a.Value.Type() == attribute.STRINGSLICE:
			in := a.Value.AsStringSlice()
			ss := make([]string, len(in))
			for i, s := range in {
				ss[i] = spanString(k, s)
			}
			out = append(out, attribute.StringSlice(k, ss))
		default:
			out = append(out, a)
		}
	}
	return out
}

func spanString(key, v string) string {
	if !valueAllowed(key) {
		return omitted
	}
	return RedactString(v)
}
