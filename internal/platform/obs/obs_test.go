package obs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const goldenPath = "../../../testdata/obs/log_golden.jsonl"

var (
	tid = trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	sid = trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}
)

func newObs(t *testing.T, buf *bytes.Buffer, opts ...Option) *Obs {
	t.Helper()
	all := append([]Option{WithWriter(buf), WithClock(clock.Fake(t0)), WithService("api"), WithStage("dev"), WithRelease("r1"),
		WithGetenv(func(string) string { return "" })}, opts...)
	o, err := New(all...)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func goldenCtx() context.Context {
	ctx := trace.ContextWithSpanContext(testCtx(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
	ctx = WithColdStart(ctx, true)
	return WithAWSRequestID(ctx, "aws-req-1")
}

func TestLogGolden(t *testing.T) {
	var b bytes.Buffer
	o := newObs(t, &b, WithLevel(Full))
	l := o.Logger(goldenCtx())
	l.Info("request", FieldMethod, "GET", FieldStatus, 200, FieldDurationMS, 12, FieldBytesOut, 512, FieldCostUnits, 1.5, FieldRateRemain, 99,
		FieldAPIKeyID, "key-1", FieldDBMS, 3, FieldDBQueries, 2, FieldDBPoolWaitMS, 0, FieldAuthzMS, 1, FieldErrorCode, "", FieldReplay, false)
	l.Debug("job", WorkerAttrs("events", "issue.created", "retry", 2)...)
	l.Warn("tick", FieldTick, "relay", FieldTickOutcome, "ok", FieldRowsClaimed, 4, FieldHandler, "relay")
	l.Error("failed", FieldErrorType, "timeout", "err", errors.New("boom"))
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, b.Bytes(), 0o644); err != nil { //nolint:gosec // G306: test fixture
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Fatalf("log golden mismatch (UPDATE_GOLDEN=1 to refresh)\ngot:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestLevelGating(t *testing.T) {
	for _, tc := range []struct {
		l     Level
		debug bool
	}{{Minimal, false}, {Standard, false}, {Full, true}} {
		var b bytes.Buffer
		l := newObs(t, &b, WithLevel(tc.l)).Logger(testCtx())
		l.Debug("d")
		l.Info("i")
		got := strings.Count(b.String(), "\n")
		if tc.debug != strings.Contains(b.String(), `"level":"debug"`) || !strings.Contains(b.String(), `"level":"info"`) || (tc.debug && got != 2) {
			t.Errorf("%v: unexpected output %q", tc.l, b.String())
		}
	}
}

func TestLevelFromEnvAndDefault(t *testing.T) {
	var b bytes.Buffer
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	o := newObs(&testing.T{}, &b, WithGetenv(get))
	if _, ok := o.cfg.Level(), true; o.cfg.Level() != Minimal || !ok {
		t.Fatalf("default level %v", o.cfg.Level())
	}
	env["OBS_LEVEL"] = "Full"
	o = newObs(t, &b, WithGetenv(get))
	if o.cfg.Level() != Full {
		t.Fatalf("env level %v", o.cfg.Level())
	}
	env["OBS_LEVEL"] = "loud"
	if _, err := New(WithGetenv(get), WithWriter(&b)); err == nil {
		t.Fatal("unknown OBS_LEVEL must be an error")
	}
	if o = newObs(t, &b, WithGetenv(get), WithLevel(Standard)); o.cfg.Level() != Standard {
		t.Fatal("WithLevel must win over env")
	}
}

func TestRedactionStillApplies(t *testing.T) {
	var b bytes.Buffer
	secret := "sk" + "_live_" + strings.Repeat("A1", 8)
	newObs(t, &b, WithLevel(Full)).Logger(testCtx()).Info("m", "free_text", secret, "service", "api", "note", "x "+secret)
	if strings.Contains(b.String(), secret) || !strings.Contains(b.String(), `"free_text":"[omitted]"`) {
		t.Fatalf("secret leaked or key not omitted: %s", b.String())
	}
}

func TestMiddlewareRequestID(t *testing.T) {
	var b bytes.Buffer
	o := newObs(t, &b, WithLevel(Minimal))
	var got string
	h := o.Middleware(httpHandler(func(ctx context.Context) {
		got = reqctx.MetaFrom(ctx).RequestID
		o.Logger(ctx).Info("in")
	}))
	rec := serve(h, map[string]string{"X-Request-Id": "abc-12345", "Traceparent": "00-" + tid.String() + "-" + sid.String() + "-01"})
	if got != "abc-12345" || rec.Header().Get(RequestIDHeader) != "abc-12345" || !strings.Contains(b.String(), `"trace_id":"`+tid.String()+`"`) {
		t.Fatalf("id %q header %q log %s", got, rec.Header().Get(RequestIDHeader), b.String())
	}
	serve(h, map[string]string{"X-Request-Id": "bad id\x01"})
	if got == "bad id\x01" || len(got) != 36 {
		t.Fatalf("invalid inbound id kept: %q", got)
	}
}

var _ = slog.LevelInfo

func TestAPIKeyIDFieldKeptKeyRedacted(t *testing.T) {
	var b bytes.Buffer
	key := "dq" + "_" + strings.Repeat("Ab3", 6)
	newObs(t, &b, WithLevel(Full)).Logger(testCtx()).Info("m", FieldAPIKeyID, "key-1", "api_key", key, "api_key_id_x", key)
	s := b.String()
	if strings.Contains(s, key) || !strings.Contains(s, `"api_key_id":"key-1"`) || !strings.Contains(s, `"api_key":"[redacted]"`) {
		t.Fatalf("api_key_id must pass, the key must not: %s", s)
	}
}
