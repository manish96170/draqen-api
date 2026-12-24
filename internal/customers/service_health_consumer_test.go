package customers

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

type fakeHealthEnq struct {
	got []string
	err error
}

func (f *fakeHealthEnq) Enqueue(_ context.Context, ws, c uuid.UUID, trigger string) error {
	f.got = append(f.got, ws.String()+"|"+c.String()+"|"+trigger)
	return f.err
}

func env(typ, payload string, cust uuid.UUID) events.Envelope {
	e := events.Envelope{ID: uuid.New(), WorkspaceID: uuid.New(), Type: typ, Payload: []byte(payload)}
	e.Meta.Scope.CustomerID = cust
	return e
}

func TestExtractHealth(t *testing.T) {
	c := uuid.New()
	if x, ok, err := ExtractHealth(env("issue_sla.breached", `{}`, c)); err != nil || !ok || x.Customer != c {
		t.Errorf("breach %v %v %v", x, ok, err)
	}
	if _, ok, _ := ExtractHealth(env("issue_sla.breached", `{}`, uuid.Nil)); ok {
		t.Error("breach without a customer")
	}
	if x, ok, err := ExtractHealth(env("csat_response.submitted", `{"response":{"customer_id":"`+c.String()+`","score":4}}`, uuid.Nil)); err != nil || !ok || x.Customer != c {
		t.Errorf("csat %v %v %v", x, ok, err)
	}
	if _, ok, _ := ExtractHealth(env("csat_response.submitted", `{"response":{"customer_id":null}}`, uuid.Nil)); ok {
		t.Error("csat without a customer")
	}
	if _, _, err := ExtractHealth(env("csat_response.submitted", `{`, uuid.Nil)); err == nil {
		t.Error("bad payload accepted")
	}
	if _, ok, _ := ExtractHealth(env("issue.created", `{}`, c)); ok {
		t.Error("other type")
	}
}

func TestHealthConsumerEnqueuesPerEventAndFailsClosed(t *testing.T) {
	c := uuid.New()
	f := &fakeHealthEnq{}
	e := env("issue_sla.breached", `{}`, c)
	if err := (&HealthConsumer{Health: f}).Handle(context.Background(), e); err != nil || len(f.got) != 1 || f.got[0] != e.WorkspaceID.String()+"|"+c.String()+"|"+e.ID.String() {
		t.Fatalf("%v %v", f.got, err)
	}
	if err := (&HealthConsumer{}).Handle(context.Background(), e); !errors.Is(err, ErrBadHealth) {
		t.Errorf("no port: %v", err)
	}
	if err := (&HealthConsumer{Health: f}).Handle(context.Background(), env("csat_response.submitted", `{`, uuid.Nil)); !errors.Is(err, events.ErrPermanent) {
		t.Errorf("bad payload: %v", err)
	}
	f.err = errors.New("down")
	if err := (&HealthConsumer{Health: f}).Handle(context.Background(), e); err == nil {
		t.Error("port error swallowed")
	}
	if err := (&HealthConsumer{Health: f}).Handle(context.Background(), env("issue.created", `{}`, c)); err != nil {
		t.Errorf("other type: %v", err)
	}
}

func TestHealthJobOptionsAreDelayedAndKeyedPerEvent(t *testing.T) {
	ws, c := uuid.New(), uuid.New()
	o1, o2 := HealthJobOpts(ws, c, "e1"), HealthJobOpts(ws, c, "e2")
	k1, k2 := o1.DedupeKey, o2.DedupeKey
	if k1 == k2 || o1.GroupKey != o2.GroupKey || o1.Delay != HealthEventDelay || HealthEventDelay.Minutes() != 10 {
		t.Fatalf("%+v %+v", o1, o2)
	}
}

func TestHealthChangedKeyIsUniquePerRevision(t *testing.T) {
	c := Customer{ID: uuid.New(), WorkspaceID: uuid.New(), Slug: "a", Version: 4}
	e1 := EventHealthChanged(c, 1, 40, 80, "watch", nil, 90, nil, nil)
	e2 := EventHealthChanged(c, 2, 80, 40, "good", nil, 90, nil, nil)
	k1, k2 := e1.IdempotencyKey, e2.IdempotencyKey
	if k1 == k2 || e1.Change != nil || e1.Audit != nil {
		t.Fatalf("%q %q change=%v audit=%v", k1, k2, e1.Change, e1.Audit)
	}
}

func TestHealthCSATAbsentCustomerIsMalformedExplicitNullIsLegit(t *testing.T) {
	for _, bad := range []string{`{}`, `{"response":{}}`, `{"response":null}`} {
		if _, _, err := ExtractHealth(env("csat_response.submitted", bad, uuid.Nil)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, ok, err := ExtractHealth(env("csat_response.submitted", `{"response":{"customer_id":null}}`, uuid.Nil)); ok || err != nil {
		t.Errorf("explicit null: %v %v", ok, err)
	}
}
