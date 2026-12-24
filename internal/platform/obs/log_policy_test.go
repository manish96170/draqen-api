package obs

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const canary = "SYNTHETIC-CANARY-VALUE"

func TestLoggerFailClosedCanaries(t *testing.T) {
	cases := map[string]func(*slog.Logger){
		"url-query":    func(l *slog.Logger) { l.Info("m", "path", "/cb?q="+canary+"&x=1") },
		"fragment":     func(l *slog.Logger) { l.Info("get /cb#access_token=" + canary) },
		"auth-header":  func(l *slog.Logger) { l.Info("Authorization: Basic " + canary + " extra") },
		"dqo-key":      func(l *slog.Logger) { l.Info("key dqo_" + canary) },
		"webhook":      func(l *slog.Logger) { l.Info("m", "webhook_secret", canary, "op", "whsec_"+canary) },
		"json-string":  func(l *slog.Logger) { l.Info("m", "op", `{"a":{"password":"`+canary+`"},"title":"`+canary+`"}`) },
		"json-msg":     func(l *slog.Logger) { l.Info(`{"token":"` + canary + `"}`) },
		"with-group":   func(l *slog.Logger) { l.WithGroup("customer").With("note", canary).Info("m", "subject", canary) },
		"group-name":   func(l *slog.Logger) { l.WithGroup(canary).Info("m", "op", "x") },
		"nested-group": func(l *slog.Logger) { l.Info("m", slog.Group("a", slog.Group("b", "title", canary, "free", canary))) },
		"any-struct":   func(l *slog.Logger) { l.Info("m", "customer", struct{ Title, Body string }{canary, canary}) },
		"unknown-str":  func(l *slog.Logger) { l.Info("m", "customer_text", canary, "foo", canary) },
		"error-key":    func(l *slog.Logger) { l.Info("m", "whatever", &strErr{canary}) },
		"cookies-body": func(l *slog.Logger) { l.Info("m", "cookies", canary, "headers", map[string]string{"X": canary}) },
	}
	for name, f := range cases {
		c, b := newTestCore(Full)
		f(c.Logger(context.Background()))
		if b.Len() == 0 || strings.Contains(b.String(), canary) {
			t.Errorf("%s: %s", name, b.String())
		}
	}
}

type strErr struct{ s string }

func (e *strErr) Error() string { return e.s }

func TestLoggerReservedKeysCannotBeForged(t *testing.T) {
	c, b := newTestCore(Standard)
	c.Logger(testCtx()).WithGroup("g").With("level", "x").Info("m", "msg", "forged", "workspace_id", "forged", "request_id", "forged", "cost", 9)
	c.Logger(testCtx()).With("workspace_id", "forged").Info("m", "actor_type", "forged", "ts", "forged", "user_id", "forged")
	for _, ln := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(ln), &m) != nil || m["workspace_id"] != wsID.String() || m["request_id"] != "req-1" {
			t.Fatalf("forged: %s", ln)
		}
		if strings.Count(ln, `"workspace_id"`) != 1 && !strings.Contains(ln, `"g":{`) {
			t.Fatalf("duplicate root key: %s", ln)
		}
		if m["user_id"] != usID.String() || m["actor_type"] != "user" || m["msg"] != "m" || m["ts"] == "forged" {
			t.Fatalf("reserved field replaced: %s", ln)
		}
	}
}

func TestLoggerTraceIDPassThroughEveryLevel(t *testing.T) {
	for _, l := range []Level{Minimal, Standard, Full} {
		c, b := newTestCore(l)
		tid := "1234567890abcdef1234567890abcdef"
		ctx := testTraceCtx(t, tid)
		c.Logger(ctx).Info("m")
		if !strings.Contains(b.String(), `"trace_id":"`+tid+`"`) {
			t.Errorf("level %v: %s", l, b.String())
		}
	}
}

func TestLoggerCostIsLive(t *testing.T) {
	c, b := newTestCore(Standard)
	cost := new(reqctx.Cost)
	ctx := reqctx.WithMeta(testCtx(), &reqctx.Meta{RequestID: "r", Cost: cost})
	l := c.Logger(ctx)
	cost.Add(2)
	l.Info("a")
	cost.Add(3)
	l.Info("b")
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if !strings.Contains(lines[0], `"cost":2`) || !strings.Contains(lines[1], `"cost":5`) {
		t.Fatalf("cost not live: %v", lines)
	}
}

func TestMinimalKeepsInfoAndErrors(t *testing.T) {
	c, b := newTestCore(Minimal)
	l := c.Logger(context.Background())
	l.Debug("d")
	l.Info("i")
	l.Error("e")
	if strings.Count(b.String(), "\n") != 2 {
		t.Fatalf("minimal: %s", b.String())
	}
}

func TestEMFBypassesAndSpanNames(t *testing.T) {
	m, b := newEMF(Full)
	m.Count(context.Background(), "http_5xx_rate", 1, Dim{"API_KEY", canary}, Dim{"Tenant-ID", "t1"}, Dim{"WorkspaceId", "w"}, Dim{"route", "/a/42/9f"},
		Dim{"title", canary}, Dim{"free", canary})
	m.Count(context.Background(), "token_"+canary, 1)
	if strings.Contains(b.String(), canary) || strings.Contains(b.String(), `"Dimensions":[["route"]]`) == false {
		t.Fatalf("emf: %s", b.String())
	}
	if strings.Contains(b.String(), `["Tenant`) || !strings.Contains(b.String(), `"Tenant-ID":"t1"`) {
		t.Fatalf("tenant must be a property only: %s", b.String())
	}
	rt := &recTracer{}
	withLevel(t, Full)
	SetTracerProvider(recProvider{t: rt})
	_, end := Span(context.Background(), "get Authorization: Bearer abcdefghij", attribute.String("cookie", canary),
		attribute.StringSlice("x", []string{canary}), attribute.Int("n", 1))
	end(nil)
	if len(rt.names) != 1 || strings.Contains(rt.names[0], "abcdefghij") {
		t.Errorf("span name: %v", rt.names)
	}
	for _, a := range rt.attrs {
		if strings.Contains(a.Value.String(), canary) {
			t.Errorf("span leaked %s", a.Key)
		}
	}
}

func testTraceCtx(t *testing.T, hex string) context.Context {
	tid, err := trace.TraceIDFromHex(hex)
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := trace.SpanIDFromHex("1234567890abcdef")
	return trace.ContextWithSpanContext(testCtx(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
}
