package bootstrap

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// ErrNoConsumerRegistry: RegisterConsumer on an App that was not built by Build (the migrate profile and a bare App have no registry).
var ErrNoConsumerRegistry = errors.New("bootstrap: this App has no events consumer registry")

func (w *wiring) consumers(context.Context) error {
	w.a.Consumers = events.NewConsumerRegistry()
	return nil
}

// RegisterConsumer is how a module adds an events consumer from its Register. The registry is the process's one ConsumerRegistry, sealed by
// the worker after every module registered, so a consumer registered later is refused (events.ErrRegistrySealed). A queue that is not routed,
// an empty or a duplicate consumer name are refused by the registry.
//
// Delivery is at least once and the inbox claims a (consumer, event) pair once per 48 hours only. Every module documents, beside its consumer,
// how its handler stays idempotent for a redelivery or a catch-up replay older than that window (B50-19): a natural key, an upsert or a
// version check, never a bare insert.
func (a *App) RegisterConsumer(c events.Consumer) error {
	if a == nil || a.Consumers == nil {
		return ErrNoConsumerRegistry
	}
	return a.Consumers.Register(c)
}
