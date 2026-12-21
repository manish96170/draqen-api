package obs

import (
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// wantOTel is true when the option or OBS_OTEL=1 asks for tracing; the default is off (F27 12.6).
func wantOTel(c *config) bool {
	if c.otel != nil {
		return *c.otel
	}
	return c.getenv("OBS_OTEL") == "1"
}

// newOTel returns the provider and whether tracing is on. Off, or on without an injected provider, it is the no-op provider: no span is
// ever created. The OTLP exporter and SDK are not a dependency of this module yet; wiring them needs a dependency decision (binary size
// and licence review) and then only calls WithTracerProvider.
func newOTel(c *config) (trace.TracerProvider, bool) {
	if !wantOTel(c) || c.tp == nil {
		return noop.NewTracerProvider(), false
	}
	return c.tp, true
}
