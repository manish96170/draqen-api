//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type regModule struct{ c events.Consumer }

func (regModule) Name() string                      { return "probe-mod" }
func (m regModule) Register(a *bootstrap.App) error { return a.RegisterConsumer(m.c) }

// A consumer a module registered through App.RegisterConsumer is the one the dispatcher invokes: exactly once for one delivery, with the
// delivery's workspace and the stored envelope; its error is transient (retried, claim rolled back); a queue without a consumer is permanent.
func TestModuleRegisteredConsumerIsInvokedByTheDispatcher(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-rules")
	c := &probe{name: "mod.consumer"}
	app := &bootstrap.App{Consumers: events.NewConsumerRegistry()}
	if err := bootstrap.Register(app, []bootstrap.Module{regModule{c}}); err != nil {
		t.Fatal(err)
	}
	app.Consumers.Seal()
	d, err := events.NewDispatcher(events.DispatcherConfig{DB: e.open(t), Registry: app.Consumers})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, ref := refOf(t, e, 1, ws)
	h := eventqueue.Handler(d, "events-rules")
	if err := h(ctx, queue.Delivery{Message: queue.Message{Kind: events.DispatchKind, WorkspaceID: ws, Payload: ref}}); err != nil {
		t.Fatal(err)
	}
	if len(c.envs) != 1 || c.envs[0].ID != id || c.envs[0].WorkspaceID != ws || c.seen[id.String()] != 1 {
		t.Fatalf("the registered consumer ran %d times: %+v", len(c.envs), c.envs)
	}
	c.fail, c.envs = errors.New("boom"), nil
	_, ref2 := refOf(t, e, 2, ws)
	err = h(ctx, queue.Delivery{Message: queue.Message{Kind: events.DispatchKind, WorkspaceID: ws, Payload: ref2}})
	if err == nil || queue.IsPermanent(err) {
		t.Fatalf("a handler error must propagate as transient: %v", err)
	}
	other := eventqueue.Handler(d, "events-sla")
	if err := other(ctx, queue.Delivery{Message: queue.Message{Kind: events.DispatchKind, WorkspaceID: ws, Payload: ref}}); !queue.IsPermanent(err) {
		t.Fatalf("a queue without a consumer: %v", err)
	}
}
