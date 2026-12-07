package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type slaConsumer struct{}

func (slaConsumer) Name() string                                  { return "sla.test" }
func (slaConsumer) Queue() string                                 { return "events-sla" }
func (slaConsumer) Handle(context.Context, events.Envelope) error { return nil }

type slaModule struct{}

func (slaModule) Name() string                    { return "sla-test" }
func (slaModule) Register(a *bootstrap.App) error { return a.RegisterConsumer(slaConsumer{}) }

func dispatchMsg(t *testing.T, q string) queue.Delivery {
	t.Helper()
	body, err := json.Marshal(map[string]any{"v": 1, "outbox_id": uuid.New(), "created_at": time.Now(), "type": "x"})
	if err != nil {
		t.Fatal(err)
	}
	return queue.Delivery{Message: queue.Message{Queue: q, Kind: events.DispatchKind, WorkspaceID: uuid.New(), Payload: body}}
}

func TestModuleConsumersFeedTheSealedRegistryOfTheEventsWorker(t *testing.T) {
	in := boot.Inputs{Out: &bytes.Buffer{}, Options: bootest.Ports(), Modules: []bootstrap.Module{slaModule{}},
		Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres")}
	p, err := boot.NewPlan(in, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	app, hs, err := build(context.Background(), p, roleEvents, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if !app.Consumers.Sealed() || len(app.Consumers.For("events-sla")) != 1 {
		t.Fatal("the module consumer must be on the sealed registry")
	}
	if app.RegisterConsumer(slaConsumer{}) == nil {
		t.Error("registration after the seal")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := hs["events-rules"](ctx, dispatchMsg(t, "events-rules")); !queue.IsPermanent(err) {
		t.Errorf("a queue without a consumer must be a permanent failure: %v", err)
	}
	if err := hs["events-sla"](ctx, dispatchMsg(t, "events-sla")); queue.IsPermanent(err) {
		t.Errorf("a queue with a consumer must reach the consumer path (here only the unreachable database stops it): %v", err)
	}
}
