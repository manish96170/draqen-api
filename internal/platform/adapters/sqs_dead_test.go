package adapters

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type deadRec struct {
	ids []string
	err error
}

func (r *deadRec) onDead(_ context.Context, d queue.Delivery, _ error) error {
	r.ids = append(r.ids, d.ID)
	return r.err
}

func TestDeadLettering(t *testing.T) {
	r := &deadRec{}
	h := newH(t, func(_ context.Context, d queue.Delivery) error {
		if d.Kind == "perm" {
			return queue.Permanent(errors.New("no"))
		}
		return errors.New("flaky")
	}, SQSOptions{Queue: "q", MaxReceive: 3, OnDead: r.onDead})
	bad := SQSMessage{MessageID: "sqs-d", Body: "{", Attributes: map[string]string{}}
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "perm", "1"), rec("b", "", "x", "2"), rec("c", "", "x", "3"), bad}})
	if err != nil || failures(resp) != `{"batchItemFailures":[{"itemIdentifier":"sqs-b"},{"itemIdentifier":"sqs-c"}]}` {
		t.Fatalf("%s %v", failures(resp), err)
	}
	if len(r.ids) != 3 || r.ids[0] != "sqs-a" || r.ids[1] != "sqs-c" || r.ids[2] != "sqs-d" {
		t.Fatalf("dead %v", r.ids)
	}
}

func TestLastReceiveRecordsEveryPath(t *testing.T) {
	r := &deadRec{}
	o := SQSOptions{Queue: "q", MaxReceive: 2, OnDead: r.onDead}
	h := newH(t, func(_ context.Context, d queue.Delivery) error {
		if d.Kind == "bad" {
			return errors.New("x")
		}
		return nil
	}, o)
	// "bad" fails, the same-group record behind it is skipped: both are on their last receive and both must be recorded
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("1", "g", "bad", "2"), rec("2", "g", "ok", "2"), rec("3", "h", "ok", "1")}})
	if err != nil || len(resp.BatchItemFailures) != 2 || len(r.ids) != 2 || r.ids[0] != "sqs-1" || r.ids[1] != "sqs-2" {
		t.Fatalf("%s %v %v", failures(resp), err, r.ids)
	}
	// no time left: the record is skipped unrun and still recorded
	r.ids = nil
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	ctx := clock.WithContext(context.Background(), clock.Fake(start))
	ctx, cancel := context.WithDeadline(ctx, start.Add(time.Second))
	defer cancel()
	resp, err = h(ctx, SQSEvent{Records: []SQSMessage{rec("9", "", "ok", "2")}})
	if err != nil || len(resp.BatchItemFailures) != 1 || len(r.ids) != 1 {
		t.Fatalf("deadline path: %s %v %v", failures(resp), err, r.ids)
	}
}

func TestRecorderFailure(t *testing.T) {
	r := &deadRec{err: errors.New("db down")}
	h := newH(t, func(context.Context, queue.Delivery) error { return errors.New("x") }, SQSOptions{Queue: "q", MaxReceive: 2, OnDead: r.onDead})
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "2")}})
	if err == nil || !errors.Is(err, r.err) || len(resp.BatchItemFailures) != 1 {
		t.Fatalf("a failing recorder at the last receive must be returned: %v %s", err, failures(resp))
	}
	// before the last receive nothing is recorded and nothing is reported; a Permanent error stays failed while the recorder fails
	r.ids = nil
	resp, err = h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if err != nil || len(r.ids) != 0 || len(resp.BatchItemFailures) != 1 {
		t.Fatalf("%v %v", err, r.ids)
	}
	perm := newH(t, func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("no")) }, SQSOptions{Queue: "q", MaxReceive: 5, OnDead: r.onDead})
	resp, err = perm(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if err != nil || len(resp.BatchItemFailures) != 1 {
		t.Fatalf("an unrecorded permanent failure must stay failed: %v %s", err, failures(resp))
	}
}

func TestSQSHandlerFailsFastWithoutRecorder(t *testing.T) {
	ok := func(context.Context, queue.Delivery) error { return nil }
	r := &deadRec{}
	for name, o := range map[string]SQSOptions{
		"no recorder":    {Queue: "q", MaxReceive: 3},
		"no max receive": {Queue: "q", OnDead: r.onDead},
		"negative max":   {Queue: "q", MaxReceive: -1, OnDead: r.onDead},
		"no queue name":  {MaxReceive: 3, OnDead: r.onDead},
	} {
		if h, err := SQSHandler(ok, o); !errors.Is(err, ErrSQSConfig) || h != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := SQSHandler(nil, SQSOptions{Queue: "q", MaxReceive: 3, OnDead: r.onDead}); !errors.Is(err, ErrSQSConfig) {
		t.Error("nil handler")
	}
}

// Nack may be called from a goroutine the handler started; run with -race.
func TestConcurrentNack(t *testing.T) {
	h := newH(t, func(_ context.Context, d queue.Delivery) error {
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); _ = d.Nack(0) }()
		}
		wg.Wait()
		return nil
	}, SQSOptions{Queue: "q"})
	resp, _ := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 1 {
		t.Fatal("a nack from another goroutine was lost")
	}
}

func deadDelivery(ws uuid.UUID, id string) queue.Delivery {
	return queue.Delivery{Message: queue.Message{Queue: "jobs-bulk", WorkspaceID: ws}, ID: id, Attempt: 5}
}

func TestDeadEventIsStableAndBounded(t *testing.T) {
	a := DeadEvent(deadDelivery(uuid.New(), "m1"), errors.New(strings.Repeat("é", 400)))
	b := DeadEvent(deadDelivery(uuid.New(), "m1"), errors.New("x"))
	if a.Type != DeadEventType || a.Entity.ID != b.Entity.ID || a.Entity.ID == DeadEvent(deadDelivery(uuid.Nil, "m2"), nil).Entity.ID {
		t.Fatalf("entity id must follow queue and message id: %v %v", a.Entity, b.Entity)
	}
	p := a.Payload.(map[string]any)
	if e := p["error"].(string); len(e) > maxDeadError || !utf8.ValidString(e) || p["queue"] != "jobs-bulk" || p["attempts"] != 5 || p["adapter"] != "sqs" {
		t.Fatalf("payload %v", p)
	}
}

func TestDeadRecorderFailureAndSystemMessage(t *testing.T) {
	dr := DeadRecorder(&testkit.DB{}, nil)
	if err := dr(context.Background(), deadDelivery(uuid.Nil, "m"), errors.New("x")); err != nil {
		t.Fatalf("a system message has no tenant stream: %v", err)
	}
	err := dr(context.Background(), deadDelivery(uuid.New(), "m"), errors.New("x"))
	if err == nil || !strings.Contains(err.Error(), DeadEventType) {
		t.Fatalf("a failing write must be returned so the batch is retried (B46-4): %v", err)
	}
	h := newH(t, func(context.Context, queue.Delivery) error { return errors.New("x") }, SQSOptions{Queue: "q", MaxReceive: 2, OnDead: dr})
	if _, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "2")}}); err == nil {
		t.Fatal("the recorder failure must surface as an invocation error")
	}
}
