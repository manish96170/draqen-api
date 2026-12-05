package boot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
)

type event struct {
	N int `json:"n"`
}

const sentinel = "SENTINEL-s3cr3t-value"

func runtime(t *testing.T, events ...string) (Runtime, *bootest.Runtime, *bytes.Buffer, context.Context) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	api := bootest.NewRuntime(t, cancel, events...)
	out := &bytes.Buffer{}
	return Runtime{API: api.Addr(), Client: api.Client(), Out: out}, api, out, ctx
}

func TestRunLambdaPostsResultsErrorsAndPanicsAndFlushesAfterEach(t *testing.T) {
	rt, api, out, ctx := runtime(t, `{"n":1}`, `{"n":2}`, `{"n":3}`)
	var flushes atomic.Int32
	var flushCtxAlive atomic.Bool
	flushCtxAlive.Store(true)
	rt.Flush = func(fctx context.Context) {
		flushes.Add(1)
		if fctx.Err() != nil {
			flushCtxAlive.Store(false)
		}
	}
	h := Typed(func(_ context.Context, e event) (event, error) {
		switch e.N {
		case 2:
			return event{}, errors.New("boom " + sentinel)
		case 3:
			panic("bad " + sentinel)
		}
		return event{N: e.N * 10}, nil
	})
	if err := RunLambda(ctx, rt, h); err != nil {
		t.Fatalf("RunLambda: %v", err)
	}
	got := api.Posted()
	if len(got) != 3 || got[0] != `response {"n":10}` || !strings.HasPrefix(got[1], "error ") || !strings.HasPrefix(got[2], "error ") {
		t.Fatalf("posted %q", got)
	}
	if flushes.Load() != 3 || !flushCtxAlive.Load() {
		t.Errorf("flush ran %d times (want after success, error and panic), alive=%v", flushes.Load(), flushCtxAlive.Load())
	}
	if !strings.Contains(got[2], `"errorType":"panic"`) || !strings.Contains(got[1], "details withheld") {
		t.Errorf("classes: %q", got[1:])
	}
	for _, b := range append(got, out.String()) {
		if strings.Contains(b, sentinel) {
			t.Fatalf("the error text or the panic value leaked: %s", b)
		}
	}
	if !strings.Contains(out.String(), "correlation_id") {
		t.Errorf("log lacks a correlation id: %s", out.String())
	}
}

func TestFlushPanicDoesNotFailTheInvocation(t *testing.T) {
	rt, api, out, ctx := runtime(t, `{"n":1}`)
	rt.Flush = func(context.Context) { panic(sentinel) }
	if err := RunLambda(ctx, rt, Typed(func(context.Context, event) (event, error) { return event{N: 7}, nil })); err != nil {
		t.Fatal(err)
	}
	if got := api.Posted(); len(got) != 1 || got[0] != `response {"n":7}` || strings.Contains(out.String(), sentinel) {
		t.Fatalf("%q %s", got, out)
	}
}

func TestTraceIDIsSetPerInvocationAndCleared(t *testing.T) {
	rt, _, _, ctx := runtime(t, `{"n":1}`)
	var seen string
	_ = RunLambda(ctx, rt, Typed(func(context.Context, event) (event, error) {
		seen = os.Getenv("_X_AMZN_TRACE_ID")
		return event{}, nil
	}))
	if seen != "Root=1-test-trace" || os.Getenv("_X_AMZN_TRACE_ID") != "" {
		t.Errorf("in handler %q, after %q", seen, os.Getenv("_X_AMZN_TRACE_ID"))
	}
}

func TestOversizedResultIsAnInvocationError(t *testing.T) {
	rt, api, _, ctx := runtime(t, `{"n":1}`)
	big := strings.Repeat("x", MaxResponse+1)
	_ = RunLambda(ctx, rt, func(context.Context, []byte) ([]byte, error) { return []byte(big), nil })
	got := api.Posted()
	if len(got) != 1 || !strings.HasPrefix(got[0], "error ") || !strings.Contains(got[0], "response-too-large") || len(got[0]) > 500 {
		t.Fatalf("posted %.200q", got)
	}
}

func TestTypedRejectsAMalformedEventWithoutQuotingIt(t *testing.T) {
	h := Typed(func(context.Context, event) (event, error) { return event{}, nil })
	_, err := h(context.Background(), []byte(`{"n":"`+sentinel+`"}`))
	if f := Describe(err); err == nil || f.Class != "bad-event" || strings.Contains(f.Detail, sentinel) {
		t.Fatalf("%v %+v", err, f)
	}
}
