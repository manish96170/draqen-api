//go:build dbtest

package eventqueue_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func dispatcher(t *testing.T, e env, m *metrics, cs ...events.Consumer) *events.Dispatcher {
	t.Helper()
	cfg := events.DispatcherConfig{DB: e.open(t), Consumers: func(string) []events.Consumer { return cs }}
	if m != nil {
		cfg.Metrics = m
	}
	d, err := events.NewDispatcher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func refOf(t testing.TB, e env, sync int, ws uuid.UUID) (id uuid.UUID, payload []byte) {
	t.Helper()
	var at time.Time
	var w any
	if ws != uuid.Nil {
		w = ws
	}
	if err := e.admin.QueryRow(context.Background(), "SELECT id, created_at FROM outbox WHERE workspace_id IS NOT DISTINCT FROM $1 AND sync_id = $2", w, sync).Scan(&id, &at); err != nil {
		t.Fatal(err)
	}
	payload, _ = json.Marshal(map[string]any{"v": 1, "outbox_id": id, "created_at": at, "type": "issue.created"})
	return id, payload
}

// The consumer gets the decoded envelope of its own workspace; the redelivery is a duplicate; a handler failure rolls the claim back; an
// instance event goes through the definer function; a reference of another workspace, a missing row and a bad message are permanent.
func TestDispatcherDeliversOnceAndFailsClosed(t *testing.T) {
	e := startPG(t)
	ws, other := uuid.New(), uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-rules")
	seed(t, e.admin, uuid.Nil, 1, 1, "events-rules")
	c := &probe{name: "c"}
	d := dispatcher(t, e, nil, c)
	ctx := context.Background()
	id, ref := refOf(t, e, 1, ws)
	for i := 0; i < 2; i++ {
		if err := d.Deliver(ctx, "events-rules", ws, events.DispatchKind, ref); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.envs) != 1 || c.envs[0].ID != id || c.envs[0].WorkspaceID != ws || c.envs[0].Type != "issue.created" || c.envs[0].Entity.Type != "issue" || !strings.Contains(string(c.envs[0].Payload), marker) {
		t.Fatalf("handled %+v", c.envs)
	}
	c.fail, c.envs = errBoom, nil
	_, ref2 := refOf(t, e, 1, uuid.Nil)
	if err := d.Deliver(ctx, "events-rules", uuid.Nil, events.DispatchKind, ref2); !errors.Is(err, errBoom) || events.IsPermanent(err) {
		t.Fatalf("handler failure: %v", err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox WHERE workspace_id IS NULL") != 0 {
		t.Fatal("a failed handler kept its claim")
	}
	c.fail = nil
	if err := d.Deliver(ctx, "events-rules", uuid.Nil, events.DispatchKind, ref2); err != nil || len(c.envs) != 1 || c.envs[0].WorkspaceID != uuid.Nil {
		t.Fatalf("instance event: %v %+v", err, c.envs)
	}
	c.envs = nil
	gone, _ := json.Marshal(map[string]any{"v": 1, "outbox_id": uuid.New(), "created_at": time.Now(), "type": "issue.created"})
	for name, call := range map[string]func() error{
		"another workspace's reference": func() error { return d.Deliver(ctx, "events-rules", other, events.DispatchKind, ref) },
		"missing row":                   func() error { return d.Deliver(ctx, "events-rules", ws, events.DispatchKind, gone) },
		"wrong kind":                    func() error { return d.Deliver(ctx, "events-rules", ws, "x.y", ref) },
		"garbage":                       func() error { return d.Deliver(ctx, "events-rules", ws, events.DispatchKind, []byte(`{`)) },
	} {
		if err := call(); !events.IsPermanent(err) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(c.envs) != 0 {
		t.Fatal("a refused reference reached a handler")
	}
	if err := dispatcherNone(t, e).Deliver(ctx, "events-rules", ws, events.DispatchKind, ref); !events.IsPermanent(err) {
		t.Fatalf("no consumer: %v", err)
	}
	h := eventqueue.Handler(d, "events-rules")
	if err := h(ctx, queue.Delivery{Message: queue.Message{Kind: "x.y", WorkspaceID: ws, Payload: ref}}); !queue.IsPermanent(err) {
		t.Fatalf("adapter: %v", err)
	}
}

func dispatcherNone(t *testing.T, e env) *events.Dispatcher { return dispatcher(t, e, nil) }

// The marker in the payload reaches the handler only: not a log line, not a metric, not an error of the relay or the dispatcher.
func TestPayloadNeverReachesLogsMetricsOrErrors(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-rules")
	m, p := &metrics{}, &recPub{}
	var errs []error
	_, err := newRelay(t, e, p, m).Sweep(context.Background(), 0)
	errs = append(errs, err)
	_, ref := refOf(t, e, 1, ws)
	c := &probe{name: "c"}
	errs = append(errs, dispatcher(t, e, m, c).Deliver(context.Background(), "events-rules", ws, events.DispatchKind, ref))
	f := newFault(e.open(t), "SELECT envelope, topics FROM outbox")
	fd, _ := events.NewDispatcher(events.DispatcherConfig{DB: f, Metrics: m, Consumers: func(string) []events.Consumer { return []events.Consumer{&probe{name: "d"}} }})
	errs = append(errs, fd.Deliver(context.Background(), "events-rules", ws, events.DispatchKind, ref))
	if f.hits.Load() == 0 || errs[2] == nil || len(c.envs) != 1 {
		t.Fatalf("setup: hits %d, errors %v, handled %d", f.hits.Load(), errs, len(c.envs))
	}
	all := logs.String()
	for _, err := range errs {
		if err != nil {
			all += err.Error()
		}
	}
	for _, d := range m.d {
		all += d.Key + d.Value
	}
	if strings.Contains(all, marker) || strings.Contains(string(mustJSON(m.v)), marker) {
		t.Fatalf("marker leaked: %s", all)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
