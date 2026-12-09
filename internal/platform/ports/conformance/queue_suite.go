package conformance

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// The queue port (internal/platform/queue) has no capability list of its own, so the suite derives the flags below from what the subject
// declares. A case runs only when the subject declares what it needs.
const (
	QueueCapOrdering   ports.Cap = "queue_group_ordering" // GroupKey serialises delivery in publish order
	QueueCapDedupe     ports.Cap = "queue_dedupe"         // DedupeKey is unique per (queue, workspace) while queued or running
	QueueCapClock      ports.Cap = "queue_clock"          // the subject can move the adapter clock (delay and backoff are clock driven)
	QueueCapVisibility ports.Cap = "queue_visibility"     // an unacknowledged delivery comes back once its visibility timeout passed
	QueueCapDeadLetter ports.Cap = "queue_dead_letter"    // the subject can count dead-lettered messages
)

// QueueSubject is what a queue factory returns. Name and Kind must be accepted by the adapter; Kind must allow at least MaxAttempts
// attempts when MaxAttempts is set.
type QueueSubject struct {
	Queue queue.Queue
	Name  string
	Kind  string
	// MaxAttempts is the number of deliveries after which Nack dead-letters the message; 0 means not declared.
	MaxAttempts int
	// Ordered declares group-key serialisation; Dedupe declares dedupe-key uniqueness.
	Ordered, Dedupe bool
	// Advance moves the adapter's clock (nil: not declared). It must not touch leases on its own.
	Advance func(d time.Duration)
	// Lease is the visibility timeout of a delivery; Expire advances the clock by d and reclaims expired deliveries (both nil/0: not declared).
	Lease  time.Duration
	Expire func(ctx context.Context, d time.Duration) error
	// Dead counts the dead-lettered messages of the subject (nil: not declared).
	Dead func(ctx context.Context) (int, error)
}

func (s QueueSubject) caps() ports.Caps {
	var f []ports.Cap
	for _, c := range []struct {
		on bool
		c  ports.Cap
	}{{s.Ordered, QueueCapOrdering}, {s.Dedupe, QueueCapDedupe}, {s.Advance != nil, QueueCapClock},
		{s.Expire != nil && s.Lease > 0, QueueCapVisibility}, {s.Dead != nil, QueueCapDeadLetter}} {
		if c.on {
			f = append(f, c.c)
		}
	}
	return ports.NewCaps(f, nil)
}

// RunQueue runs the queue suite against the adapter the factory builds (F00 2.2, ADR-014). The factory returns an empty subject per case.
func RunQueue(t *testing.T, f Factory[QueueSubject]) {
	t.Helper()
	execute(tRunner{t}, f, QueueSubject.caps, queueCases())
}

// queueWait bounds how long a case waits for a delivery; queueQuiet is how long it watches for one that must not come.
var (
	queueWait  = 10 * time.Second
	queueQuiet = 150 * time.Millisecond
)

type qx struct {
	t  T
	s  QueueSubject
	ws [16]byte // a uuid; the ports tree imports no third-party package
}

func qCase(name string, fn func(x qx), needs ...ports.Cap) Case[QueueSubject] {
	return Case[QueueSubject]{Name: name, Needs: needs, Run: func(t T, s QueueSubject) { fn(qx{t: t, s: s, ws: ids.New()}) }}
}

func queueCases() []Case[QueueSubject] {
	return append(append(queueDeliveryCases(), queueFlowCases()...), queueLeaseCases()...)
}

func (x qx) msg(payload string) queue.Message {
	return queue.Message{Queue: x.s.Name, Kind: x.s.Kind, WorkspaceID: x.ws, Payload: []byte(payload)}
}

func (x qx) pub(m ...queue.Message) {
	x.t.Helper()
	noErr(x.t, x.s.Queue.Publish(bg(), m...), "publish")
}

// run subscribes in the background; the cleanup stops it and waits, so no handler outlives its case.
func (x qx) run(h queue.Handler, concurrency int) {
	x.t.Helper()
	ctx, cancel := context.WithCancel(bg())
	done := make(chan error, 1)
	go func() { done <- x.s.Queue.Subscribe(ctx, x.s.Name, h, queue.SubOpts{Concurrency: concurrency}) }()
	x.t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				x.t.Errorf("subscribe returned %v", err)
			}
		case <-time.After(queueWait):
			x.t.Errorf("subscribe did not return after cancel")
		}
	})
}

// collect subscribes with a handler that forwards every delivery to the returned channel and then returns reply(d).
func (x qx) collect(concurrency int, reply func(d queue.Delivery) error) <-chan queue.Delivery {
	return x.collectCtx(concurrency, func(_ context.Context, d queue.Delivery) error {
		if reply == nil {
			return nil
		}
		return reply(d)
	})
}

func (x qx) collectCtx(concurrency int, h queue.Handler) <-chan queue.Delivery {
	ch := make(chan queue.Delivery, 256)
	x.run(func(ctx context.Context, d queue.Delivery) error {
		ch <- d
		return h(ctx, d)
	}, concurrency)
	return ch
}

func (x qx) recv(ch <-chan queue.Delivery) queue.Delivery {
	x.t.Helper()
	select {
	case d := <-ch:
		return d
	case <-time.After(queueWait):
		x.t.Fatalf("no delivery within %s", queueWait)
		return queue.Delivery{}
	}
}

func (x qx) quiet(ch <-chan queue.Delivery) {
	x.t.Helper()
	select {
	case d := <-ch:
		x.t.Errorf("unexpected delivery of attempt %d", d.Attempt)
	case <-time.After(queueQuiet):
	}
}

func (x qx) waitDead(want int) {
	x.t.Helper()
	deadline := time.After(queueWait)
	for {
		n, err := x.s.Dead(bg())
		noErr(x.t, err, "dead count")
		if n == want {
			return
		}
		select {
		case <-deadline:
			x.t.Fatalf("dead-lettered %d, want %d", n, want)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
