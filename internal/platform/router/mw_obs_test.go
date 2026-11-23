package router

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

type rec struct {
	mu sync.Mutex
	n  []string
}

func (r *rec) Count(_ context.Context, name string, v float64, d ...obs.Dim) {
	r.add("c:" + name + dims(d))
}

func (r *rec) Timing(_ context.Context, name string, _ time.Duration, d ...obs.Dim) {
	r.add("t:" + name + dims(d))
}

func (r *rec) add(s string) { r.mu.Lock(); r.n = append(r.n, s); r.mu.Unlock() }

func dims(d []obs.Dim) string {
	var b strings.Builder
	for _, x := range d {
		b.WriteString(" " + x.Key + "=" + x.Value)
	}
	return b.String()
}

func TestObsLevels(t *testing.T) {
	for _, c := range []struct {
		lvl  obs.Level
		logs bool
		span bool
	}{{obs.Minimal, false, false}, {obs.Standard, true, true}, {obs.Full, true, true}} {
		var buf bytes.Buffer
		m, spans := &rec{}, 0
		d := Deps{Metrics: m, Level: c.lvl, Logger: slog.New(slog.NewTextHandler(&buf, nil)),
			Trace: func(ctx context.Context, _ string) (context.Context, func(int)) { return ctx, func(int) { spans++ } }}
		h := build(t, d, handlers(nil))
		do(h, "GET", "/v1/things/secret-id?token=hunter2", map[string]string{"Authorization": "Bearer hunter2"}, "")
		if len(m.n) != 2 || m.n[0] != "c:http.requests operation=getThing method=GET status=200" {
			t.Fatalf("level %d metrics: %v", c.lvl, m.n)
		}
		if (buf.Len() > 0) != c.logs || (spans == 1) != c.span {
			t.Fatalf("level %d: log %q spans %d", c.lvl, buf.String(), spans)
		}
		if s := buf.String(); strings.Contains(s, "hunter2") || strings.Contains(s, "secret-id") || (c.logs && !strings.Contains(s, "route=/v1/things/{id}")) {
			t.Fatalf("log leaks or lacks the template: %s", s)
		}
	}
}

func TestObsSeesErrorStatusAndPanics(t *testing.T) {
	m := &rec{}
	h := build(t, Deps{Metrics: m}, handlers(map[string]Handler{
		"listThings": failWith(errors.New("db down")),
		"getMine":    func(context.Context, *Request) (*Response, error) { panic("x") },
	}))
	do(h, "GET", "/v1/things", nil, "")
	do(h, "GET", "/v1/things/mine", nil, "")
	do(h, "GET", "/v1/unknown", nil, "")
	want := []string{"status=500", "c:http.panics", "status=500", "operation=unmatched method=GET status=404"}
	got := strings.Join(m.n, "|")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("metrics %q lack %q", got, w)
		}
	}
}
