package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func TestReviewSecretsAndPII(t *testing.T) {
	const marker = "SYNTHETIC-CANARY-VALUE"
	cases := map[string]func(*slog.Logger){
		"cookie-tail":   func(l *slog.Logger) { l.Info("Cookie: first=one; session=" + marker) },
		"api-key":       func(l *slog.Logger) { l.Info("failed dq_abcdefgh_" + marker) },
		"foreign-error": func(l *slog.Logger) { l.Error("error", "err", errors.New("provider response "+marker)) },
		"title":         func(l *slog.Logger) { l.Info("issue", "title", marker) },
		"body-group":    func(l *slog.Logger) { l.Info("request", slog.Group("body", "text", marker)) },
		"attribute-key": func(l *slog.Logger) { l.Info("request", marker, "x") },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			c, b := newTestCore(Full)
			f(c.Logger(context.Background()))
			if strings.Contains(b.String(), marker) {
				t.Fatalf("unredacted canary: %s", b.String())
			}
		})
	}
}

func TestReviewTraceIDAndTenantInjection(t *testing.T) {
	c, b := newTestCore(Standard)
	tid, _ := trace.TraceIDFromHex("1234567890abcdef1234567890abcdef")
	sid, _ := trace.SpanIDFromHex("1234567890abcdef")
	ctx := trace.ContextWithSpanContext(testCtx(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
	c.Logger(ctx).Info("m", "workspace_id", "forged")
	var m map[string]any
	if err := json.Unmarshal(b.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m["trace_id"] != tid.String() {
		t.Errorf("trace_id lost: %v", m["trace_id"])
	}
	if m["workspace_id"] != wsID.String() {
		t.Errorf("tenant forged: %v; raw: %s", m["workspace_id"], b.String())
	}
}

func TestReviewEMFUntrustedDimensions(t *testing.T) {
	m, b := newEMF(Standard)
	m.Count(context.Background(), "requests", 1, Dim{"api_key", "SYNTHETIC-CANARY-VALUE"}, Dim{"tenant_id", "tenant-one"}, Dim{"route", "/items/user-123"})
	if strings.Contains(b.String(), "SYNTHETIC-CANARY-VALUE") {
		t.Errorf("secret dimension leaked: %s", b.String())
	}
	if strings.Contains(b.String(), `"Dimensions":[["api_key","route","tenant_id"]]`) {
		t.Errorf("unbounded dimensions accepted: %s", b.String())
	}
}

func TestReviewSpanSensitiveAttrs(t *testing.T) {
	rt := &recTracer{}
	withLevel(t, Full)
	SetTracerProvider(recProvider{t: rt})
	_, end := Span(context.Background(), "request", attribute.String("authorization", "SYNTHETIC-CANARY-VALUE"), attribute.StringSlice("payload", []string{"SYNTHETIC-CANARY-VALUE"}))
	end(nil)
	for _, a := range rt.attrs {
		if strings.Contains(a.Value.String(), "SYNTHETIC-CANARY-VALUE") {
			t.Errorf("span leaked: %s=%s", a.Key, a.Value.String())
		}
	}
}

func TestReviewMinimalInfo(t *testing.T) {
	var b bytes.Buffer
	NewCore(Config{Out: &b, Level: StaticLevel(Minimal)}).Logger(context.Background()).Info("expected info")
	if b.Len() == 0 {
		t.Fatal("minimal drops INFO")
	}
}
