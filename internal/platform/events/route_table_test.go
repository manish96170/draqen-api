package events

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestRouteOfKnownAndUnknownTopics(t *testing.T) {
	if len(Topics()) != 16 {
		t.Fatalf("%d topics, events.md 5.1 lists 16", len(Topics()))
	}
	for _, topic := range Topics() {
		if r, err := RouteOf(topic); err != nil || r.Queue == "" {
			t.Fatalf("%s: %+v %v", topic, r, err)
		}
	}
	if r, _ := RouteOf("events-audit-siem.fifo"); r.Queue != "events-audit-siem" || !r.Grouped {
		t.Fatalf("siem route %+v", r)
	}
	if r, _ := RouteOf("events-webhooks"); r.Grouped {
		t.Fatal("webhooks take no ordering key")
	}
	for _, bad := range []string{"", "events-unknown", "EVENTS-RULES", "events-rules "} {
		if _, err := RouteOf(bad); !errors.Is(err, ErrNoRoute) {
			t.Fatalf("%q routed: %v", bad, err)
		}
	}
}

type fakeConsumer struct{ name, queue string }

func (f fakeConsumer) Name() string                           { return f.name }
func (f fakeConsumer) Queue() string                          { return f.queue }
func (f fakeConsumer) Handle(context.Context, Envelope) error { return nil }

func TestRegistryRefusesUnroutableDuplicateAndSealedWrites(t *testing.T) {
	r := NewConsumerRegistry()
	for name, c := range map[string]Consumer{"nil": nil, "no name": fakeConsumer{"", "events-rules"}, "bad queue": fakeConsumer{"x", "nope"}} {
		if r.Register(c) == nil {
			t.Fatalf("%s: Register accepted it", name)
		}
	}
	if err := r.Register(fakeConsumer{"unit-test-consumer", "events-rules"}); err != nil {
		t.Fatal(err)
	}
	if r.Register(fakeConsumer{"unit-test-consumer", "events-index"}) == nil {
		t.Fatal("a duplicate name was accepted")
	}
	if got := r.For("events-rules"); len(got) != 0 {
		t.Fatal("an unsealed registry delivered consumers")
	}
	r.Seal()
	if got := r.For("events-rules"); len(got) != 1 {
		t.Fatalf("registered %d", len(got))
	}
	if err := r.Register(fakeConsumer{"late", "events-rules"}); !errors.Is(err, ErrRegistrySealed) {
		t.Fatalf("a write after Seal was accepted: %v", err)
	}
	if got := r.For("events-rules"); len(got) != 1 {
		t.Fatal("a sealed registry changed")
	}
	if _, err := NewDispatcher(DispatcherConfig{DB: nilDB{}}); err == nil {
		t.Fatal("dispatcher without consumers was accepted")
	}
}

func TestDeliverRefusesWhatIsNotADispatchBeforeAnyIO(t *testing.T) {
	d, err := NewDispatcher(DispatcherConfig{DB: nilDB{}, Registry: sealedOf(fakeConsumer{"c", "events-rules"})})
	if err != nil {
		t.Fatal(err)
	}
	ok := `{"v":1,"outbox_id":"` + uuid.NewString() + `","created_at":"2026-11-24T10:00:00Z","type":"x"}`
	for name, c := range map[string]struct{ kind, body string }{"kind": {"job.x", ok}, "json": {DispatchKind, "{"}, "version": {DispatchKind, `{"v":2}`},
		"nil id": {DispatchKind, `{"v":1,"outbox_id":"00000000-0000-0000-0000-000000000000","created_at":"2026-11-24T10:00:00Z"}`}} {
		if err := d.Deliver(context.Background(), "events-rules", uuid.New(), c.kind, []byte(c.body)); !IsPermanent(err) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := NewDispatcher(DispatcherConfig{}); err == nil {
		t.Fatal("a dispatcher without a DB")
	}
	if _, err := NewRelay(RelayConfig{}); err == nil {
		t.Fatal("a relay without DB and Publisher")
	}
}

func TestContractChecksAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range contractChecks {
		if c.what == "" || c.kind == "" || seen[c.what] {
			t.Fatalf("bad or duplicate check %q", c.what)
		}
		seen[c.what] = true
	}
	if len(contractChecks) != 35 {
		t.Fatalf("%d checks", len(contractChecks))
	}
}

func sealedOf(cs ...Consumer) *ConsumerRegistry {
	r := NewConsumerRegistry()
	for _, c := range cs {
		if err := r.Register(c); err != nil {
			panic(err)
		}
	}
	r.Seal()
	return r
}

func TestDeliverRetriesWhileRegistryUnsealed(t *testing.T) {
	d, _ := NewDispatcher(DispatcherConfig{DB: nilDB{}, Registry: NewConsumerRegistry()})
	ok := `{"v":1,"outbox_id":"` + uuid.NewString() + `","created_at":"2026-11-24T10:00:00Z","type":"x"}`
	if err := d.Deliver(context.Background(), "events-rules", uuid.New(), DispatchKind, []byte(ok)); err == nil || IsPermanent(err) {
		t.Fatalf("unsealed registry must be a retry, got %v", err)
	}
}
