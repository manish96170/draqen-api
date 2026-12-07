package adapters

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// noTx fails the test when the recorder opens a transaction: a refused message must not reach the database.
type noTx struct {
	db.DB
	t *testing.T
}

func (n noTx) WithTx(context.Context, db.TxOptions, func(context.Context, db.Tx) error) error {
	n.t.Error("a transaction was opened for a message that must not be recorded")
	return errors.New("unexpected")
}

func deadDelivery(ws uuid.UUID, id string) queue.Delivery {
	return queue.Delivery{Message: queue.Message{Queue: "jobs-bulk", Kind: "k", WorkspaceID: ws}, ID: id, Attempt: 5}
}

// The event type is in the real generated catalogue (not a test stand-in); removing it from the catalogue fails this test.
func TestDeadEventTypeIsInTheGeneratedCatalogue(t *testing.T) {
	e, ok := eventcat.Lookup(DeadEventType)
	if !ok || e.Type != DeadEventType || e.Visibility != "internal" || e.Audit || e.Idempotency == "" || e.Idempotency == "n/a" {
		t.Fatalf("catalogue entry %v %+v", ok, e)
	}
	if ev := DeadEvent(deadDelivery(uuid.New(), "m"), nil); ev.Type != e.Type || ev.Visibility != e.Visibility || ev.IdempotencyKey == "" {
		t.Fatalf("event %+v does not fit the entry", ev)
	}
}

func TestDeadEventIsStableAndStoresOnlyAClass(t *testing.T) {
	secret := strings.Repeat("é", 400) + " password=hunter2"
	a := DeadEvent(deadDelivery(uuid.New(), "m1"), errors.New(secret))
	b := DeadEvent(deadDelivery(uuid.New(), "m1"), errors.New("x"))
	if a.Entity.ID != b.Entity.ID || a.Entity.ID == DeadEvent(deadDelivery(uuid.Nil, "m2"), nil).Entity.ID {
		t.Fatalf("entity id must follow queue and message id")
	}
	p := a.Payload.(map[string]any)
	if p["error"] != "handler_error" || p["queue"] != "jobs-bulk" || p["attempts"] != 5 || p["adapter"] != "sqs" {
		t.Fatalf("payload %v", p)
	}
	for err, want := range map[error]string{queue.Permanent(errors.New("s3cret")): "permanent", queue.ErrBadMessage: "bad_message", errNoTime: "no_time", errGroupSkipped: "group_skipped", errPanicked: "panic"} {
		if got := deadClass(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}

func TestDeadRecorderRefusesWhatItCannotAttribute(t *testing.T) {
	known, other := uuid.New(), uuid.New()
	rs := &testkit.WorkspaceResolver{}
	rs.Add(identity.Workspace{ID: known, Slug: "a", Status: "active"})
	rs.Add(identity.Workspace{ID: other, Slug: "b", Status: "suspended"})
	rec, err := DeadRecorder(noTx{t: t}, nil, rs)
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]queue.Delivery{
		"forged workspace":   deadDelivery(uuid.New(), "m"),
		"inactive workspace": deadDelivery(other, "m"),
		"malformed body":     {ID: "m", Attempt: 5},
		"no kind, workspace": {Message: queue.Message{WorkspaceID: known}, ID: "m"},
	} {
		if err := rec(context.Background(), m, errors.New("x")); !errors.Is(err, ErrDeadUnrecorded) {
			t.Errorf("%s: %v", name, err)
		}
	}
	rs.SetErr(errors.New("lookup down"))
	if err := rec(context.Background(), deadDelivery(known, "m"), nil); err == nil || errors.Is(err, ErrDeadUnrecorded) {
		t.Errorf("an infrastructure failure must be a retryable error: %v", err)
	}
	if _, err := DeadRecorder(nil, nil, rs); err == nil {
		t.Error("nil DB")
	}
	if _, err := DeadRecorder(noTx{t: t}, nil, nil); err == nil {
		t.Error("nil resolver")
	}
}

// An unattributable message at its last receive stays a batch item failure (SQS redrives it) and does not fail the whole invocation.
func TestUnrecordedMessageIsRedrivenWithoutAnInvocationError(t *testing.T) {
	rec, _ := DeadRecorder(noTx{t: t}, nil, &testkit.WorkspaceResolver{})
	h := newH(t, func(context.Context, queue.Delivery) error { return errors.New("x") }, SQSOptions{Queue: "q", MaxReceive: 2, OnDead: rec})
	bad := SQSMessage{MessageID: "sqs-bad", Body: "{", Attributes: map[string]string{"ApproximateReceiveCount": "2"}}
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{bad, rec2("a")}})
	if err != nil || len(resp.BatchItemFailures) != 2 {
		t.Fatalf("%s %v", failures(resp), err)
	}
}

func rec2(id string) SQSMessage { return rec(id, "", "k", "2") }

// B46-4: a failing write of a real workspace is returned, so the batch is retried.
func TestDeadRecorderWriteFailureIsReturned(t *testing.T) {
	ws := uuid.New()
	rs := &testkit.WorkspaceResolver{}
	rs.Add(identity.Workspace{ID: ws, Slug: "a", Status: "active"})
	rec, _ := DeadRecorder(&testkit.DB{}, nil, rs)
	err := rec(context.Background(), deadDelivery(ws, "m"), errors.New("x"))
	if err == nil || errors.Is(err, ErrDeadUnrecorded) || !strings.Contains(err.Error(), DeadEventType) {
		t.Fatalf("%v", err)
	}
}

// Equal SQS message ids on two queues are two messages: the key and the entity id carry the queue; a replay of one queue and id is stable.
func TestDeadEventKeyAndEntityCarryTheQueue(t *testing.T) {
	ws := uuid.New()
	mk := func(q, id string) queue.Delivery {
		d := deadDelivery(ws, id)
		d.Queue = q
		return d
	}
	a, b, again := DeadEvent(mk("jobs-bulk", "m"), nil), DeadEvent(mk("jobs-import", "m"), nil), DeadEvent(mk("jobs-bulk", "m"), nil)
	if a.IdempotencyKey == b.IdempotencyKey || a.Entity.ID == b.Entity.ID {
		t.Fatalf("two queues collide: %v %v", a.IdempotencyKey, b.IdempotencyKey)
	}
	if a.IdempotencyKey != again.IdempotencyKey || a.Entity.ID != again.Entity.ID {
		t.Fatal("a replay must give the same key and entity id")
	}
}
