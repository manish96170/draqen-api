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

func TestRegisterRefusesUnroutableAndDuplicateConsumers(t *testing.T) {
	for name, c := range map[string]Consumer{"nil": nil, "no name": fakeConsumer{"", "events-rules"}, "bad queue": fakeConsumer{"x", "nope"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s: Register accepted it", name)
				}
			}()
			Register(c)
		}()
	}
	Register(fakeConsumer{"unit-test-consumer", "events-rules"})
	defer func() {
		if recover() == nil {
			t.Fatal("a duplicate name was accepted")
		}
		regList.Store(nil)
	}()
	if got := registered("events-rules"); len(got) != 1 {
		t.Fatalf("registered %d", len(got))
	}
	Register(fakeConsumer{"unit-test-consumer", "events-index"})
}

func TestDeliverRefusesWhatIsNotADispatchBeforeAnyIO(t *testing.T) {
	d, err := NewDispatcher(DispatcherConfig{DB: nilDB{}, Consumers: func(string) []Consumer { return []Consumer{fakeConsumer{"c", "events-rules"}} }})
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
	if len(contractChecks) != 26 {
		t.Fatalf("%d checks", len(contractChecks))
	}
}
