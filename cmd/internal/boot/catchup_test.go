package boot

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

type fakeCatch struct {
	due, one atomic.Int32
	limit    atomic.Int32
	health   events.CatchUpHealth
	signals  chan events.CatchUpSignal
}

func (f *fakeCatch) CatchUp(_ context.Context, s events.CatchUpSignal) (int, error) {
	f.one.Add(1)
	f.signals <- s
	return 0, nil
}

func (f *fakeCatch) CatchUpDue(_ context.Context, n int) (int, error) {
	f.due.Add(1)
	f.limit.Store(int32(n))
	return 0, nil
}

func (f *fakeCatch) CatchUpHealth() events.CatchUpHealth { return f.health }

type countMetrics struct {
	obs.Metrics
	mu sync.Mutex
	n  map[string]float64
}

func (c *countMetrics) Count(_ context.Context, name string, v float64, _ ...obs.Dim) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[name] += v
}

func TestCatchUpLoopRunsDueOnATickerServesSignalsAndStopsOnShutdown(t *testing.T) {
	f := &fakeCatch{signals: make(chan events.CatchUpSignal, 1), health: events.CatchUpHealth{Leaked: 1}}
	var out bytes.Buffer
	m := &countMetrics{n: map[string]float64{}}
	c := NewCatchUp(f, 5*time.Millisecond, &out, m)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	c.Signal(ctx, events.CatchUpSignal{Queue: "events-sla", Workspace: uuid.New()})
	if s := <-f.signals; s.Queue != "events-sla" {
		t.Fatalf("%+v", s)
	}
	for f.due.Load() < 3 {
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the loop must stop on shutdown")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if f.limit.Load() != CatchUpBatch || m.n["consumer_catchup_leaked_slots"] < 1 || !bytes.Contains(out.Bytes(), []byte("catchup-leaked")) {
		t.Errorf("limit=%d metrics=%v log=%s", f.limit.Load(), m.n, out.String())
	}
}

func TestSignalDropsWhenTheQueueIsFullAndCountsIt(t *testing.T) {
	m := &countMetrics{n: map[string]float64{}}
	c := NewCatchUp(nil, 0, nil, m)
	for i := 0; i < signalBuffer+3; i++ {
		c.Signal(context.Background(), events.CatchUpSignal{Queue: "events-sla"})
	}
	if len(c.sig) != signalBuffer || m.n["consumer_catchup_signal_dropped_total"] != 3 {
		t.Fatalf("queued %d dropped %v", len(c.sig), m.n)
	}
}

type slaConsumer struct{}

func (slaConsumer) Name() string                                  { return "sla.test" }
func (slaConsumer) Queue() string                                 { return "events-sla" }
func (slaConsumer) Handle(context.Context, events.Envelope) error { return nil }

func wiringApp(t *testing.T, withConsumer bool) *bootstrap.App {
	t.Helper()
	app := &bootstrap.App{DB: &txSpy{}, Consumers: events.NewConsumerRegistry()}
	if withConsumer {
		if err := app.RegisterConsumer(slaConsumer{}); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

// OnCatchUp, the loop and the one shared limiter are wired together, only when switched on and only with a registered consumer (B50-19).
func TestEventsWiringEnablesCatchUpTogetherOrNotAtAll(t *testing.T) {
	on := &Plan{CatchUp: CatchUpConfig{Enabled: true, Max: 3}}
	ev, err := EventsWiring(wiringApp(t, true), on)
	if err != nil {
		t.Fatal(err)
	}
	if ev.CatchUp == nil || ev.Config.OnCatchUp == nil || ev.Config.Limiter == nil || ev.Config.MaxCatchUps != 3 || ev.CatchUp.d != ev.Dispatcher {
		t.Fatalf("not wired together: %+v", ev)
	}
	for name, c := range map[string]struct {
		p   *Plan
		app *bootstrap.App
	}{
		"switch off":   {&Plan{}, wiringApp(t, true)},
		"no consumer":  {on, wiringApp(t, false)},
		"max set, off": {&Plan{CatchUp: CatchUpConfig{Max: 3}}, wiringApp(t, true)},
	} {
		ev, err := EventsWiring(c.app, c.p)
		if err != nil || ev.CatchUp != nil || ev.Config.OnCatchUp != nil || ev.Config.Limiter != nil {
			t.Errorf("%s: partly wired: %+v %v", name, ev, err)
		}
	}
}

type spyWorkspaces struct{ asked atomic.Int32 }

func (w *spyWorkspaces) Resolve(context.Context, string) (identity.Workspace, error) {
	w.asked.Add(1)
	return identity.Workspace{}, tenancy.ErrWorkspaceNotFound
}

func TestDeadRecorderForFailsClosedWithoutAResolverAndUsesTheResolverOtherwise(t *testing.T) {
	app := wiringApp(t, false)
	p := &Plan{}
	if _, err := p.DeadRecorderFor(app); err == nil || p.HasDeadRecorder() {
		t.Fatal("no recorder without a resolver: fail closed")
	}
	ws := &spyWorkspaces{}
	p.Workspaces = ws
	rec, err := p.DeadRecorderFor(app)
	if err != nil || !p.HasDeadRecorder() {
		t.Fatalf("%v", err)
	}
	d := queue.Delivery{Message: queue.Message{Queue: "events-sla", Kind: "k", WorkspaceID: uuid.New()}}
	if err := rec(context.Background(), d, nil); !errors.Is(err, adapters.ErrDeadUnrecorded) || ws.asked.Load() != 1 {
		t.Fatalf("the recorder must resolve the workspace through the injected resolver: %v asked=%d", err, ws.asked.Load())
	}
	own := func(context.Context, queue.Delivery, error) error { return nil }
	p.OnDead = own
	if got, _ := p.DeadRecorderFor(app); got == nil {
		t.Fatal("an injected recorder wins")
	}
}
