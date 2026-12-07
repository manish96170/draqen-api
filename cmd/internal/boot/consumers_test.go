package boot

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

type regConsumer struct{}

func (regConsumer) Name() string                                      { return "sla.timer" }
func (regConsumer) Queue() string                                     { return "events-sla" }
func (regConsumer) Handle(_ context.Context, _ events.Envelope) error { return nil }

func TestSealConsumersEndsRegistrationAndNeedsARegistry(t *testing.T) {
	if _, err := SealConsumers(&bootstrap.App{}); !errors.Is(err, ErrNoConsumers) {
		t.Fatalf("%v", err)
	}
	if _, err := SealConsumers(nil); !errors.Is(err, ErrNoConsumers) {
		t.Fatalf("nil: %v", err)
	}
	app := &bootstrap.App{Consumers: events.NewConsumerRegistry()}
	if err := app.RegisterConsumer(regConsumer{}); err != nil {
		t.Fatal(err)
	}
	reg, err := SealConsumers(app)
	if err != nil || !reg.Sealed() || len(reg.For("events-sla")) != 1 || len(reg.For("events-slo")) != 0 {
		t.Fatalf("%v", err)
	}
	if !errors.Is(app.RegisterConsumer(regConsumer{}), events.ErrRegistrySealed) {
		t.Error("registration after the seal")
	}
}
