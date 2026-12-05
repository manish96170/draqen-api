package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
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
	h := SQSHandler(func(_ context.Context, d queue.Delivery) error {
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
	if len(r.ids) != 3 || r.ids[0] != jobID("a") || r.ids[1] != jobID("c") || r.ids[2] != "sqs-d" {
		t.Fatalf("dead %v", r.ids)
	}
}

func TestLastReceiveRecordsEveryPath(t *testing.T) {
	r := &deadRec{}
	o := SQSOptions{Queue: "q", MaxReceive: 2, OnDead: r.onDead}
	h := SQSHandler(func(_ context.Context, d queue.Delivery) error {
		if d.Kind == "bad" {
			return errors.New("x")
		}
		return nil
	}, o)
	// "bad" fails, the same-group record behind it is skipped: both are on their last receive and both must be recorded
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("1", "g", "bad", "2"), rec("2", "g", "ok", "2"), rec("3", "h", "ok", "1")}})
	if err != nil || len(resp.BatchItemFailures) != 2 || len(r.ids) != 2 || r.ids[0] != jobID("1") || r.ids[1] != jobID("2") {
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
	h := SQSHandler(func(context.Context, queue.Delivery) error { return errors.New("x") }, SQSOptions{Queue: "q", MaxReceive: 2, OnDead: r.onDead})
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
	perm := SQSHandler(func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("no")) }, SQSOptions{Queue: "q", MaxReceive: 5, OnDead: r.onDead})
	resp, err = perm(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if err != nil || len(resp.BatchItemFailures) != 1 {
		t.Fatalf("an unrecorded permanent failure must stay failed: %v %s", err, failures(resp))
	}
	none := SQSHandler(func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("no")) }, SQSOptions{Queue: "q"})
	if resp, _ = none(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}}); len(resp.BatchItemFailures) != 1 {
		t.Fatal("a permanent error without a recorder must not be dropped")
	}
}
