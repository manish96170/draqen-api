package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

type fakeConsumer struct{ name, queue string }

func (c fakeConsumer) Name() string                                { return c.name }
func (c fakeConsumer) Queue() string                               { return c.queue }
func (fakeConsumer) Handle(context.Context, events.Envelope) error { return nil }

type ptrConsumer struct{ fakeConsumer }

func (c *ptrConsumer) Name() string { return c.fakeConsumer.name }

type consumerMod struct{ c events.Consumer }

func (consumerMod) Name() string              { return "mod" }
func (m consumerMod) Register(app *App) error { return app.RegisterConsumer(m.c) }

func TestModulesRegisterConsumersOnTheAppRegistry(t *testing.T) {
	a := &App{}
	if err := (&wiring{a: a}).consumers(context.Background()); err != nil || a.Consumers == nil {
		t.Fatalf("%v", err)
	}
	if err := Register(a, []Module{consumerMod{fakeConsumer{"sla.timer", "events-sla"}}}); err != nil {
		t.Fatal(err)
	}
	if len(a.Consumers.For("events-sla")) != 0 {
		t.Fatal("an unsealed registry must deliver nothing")
	}
	a.Consumers.Seal()
	if got := a.Consumers.For("events-sla"); len(got) != 1 || got[0].Name() != "sla.timer" {
		t.Fatalf("%v", got)
	}
	if err := a.RegisterConsumer(fakeConsumer{"late", "events-sla"}); !errors.Is(err, events.ErrRegistrySealed) {
		t.Errorf("after Seal: %v", err)
	}
}

func TestRegisterConsumerRefusesBadConsumersAndAppsWithoutARegistry(t *testing.T) {
	if err := (&App{}).RegisterConsumer(fakeConsumer{"x", "events-sla"}); !errors.Is(err, ErrNoConsumerRegistry) {
		t.Errorf("no registry: %v", err)
	}
	var none *App
	if err := none.RegisterConsumer(fakeConsumer{"x", "events-sla"}); !errors.Is(err, ErrNoConsumerRegistry) {
		t.Errorf("nil app: %v", err)
	}
	a := &App{Consumers: events.NewConsumerRegistry()}
	for name, c := range map[string]events.Consumer{"nil": nil, "typed nil": (*ptrConsumer)(nil), "no name": fakeConsumer{"", "events-sla"}, "unrouted queue": fakeConsumer{"x", "nope"}} {
		if err := a.RegisterConsumer(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := a.RegisterConsumer(fakeConsumer{"x", "events-sla"}); err != nil {
		t.Fatal(err)
	}
	if err := a.RegisterConsumer(fakeConsumer{"x", "events-sla"}); err == nil {
		t.Error("duplicate name accepted")
	}
}
