package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func rec(id, group, kind string, recv string) SQSMessage {
	return SQSMessage{MessageID: id, Body: `{"v":1,"kind":"` + kind + `","workspace_id":"00000000-0000-0000-0000-000000000001","payload":{"n":1},"meta":{}}`,
		Attributes: map[string]string{"MessageGroupId": group, "MessageDeduplicationId": "d-" + id, "ApproximateReceiveCount": recv}}
}

func TestPartialBatchResponse(t *testing.T) {
	var ran []string
	h := SQSHandler(func(_ context.Context, d queue.Delivery) error {
		ran = append(ran, d.ID)
		switch d.Kind {
		case "bad":
			return errors.New("retry me")
		case "panic":
			panic("x")
		}
		if d.DedupeKey != "d-"+d.ID || d.Queue != "q-events" || d.Attempt != 1 || string(d.Payload) != `{"n":1}` {
			t.Errorf("delivery %+v", d)
		}
		return nil
	}, SQSOptions{Queue: "q-events"})
	ev := SQSEvent{Records: []SQSMessage{rec("1", "g1", "ok", "1"), rec("2", "g2", "bad", "1"), rec("3", "g2", "ok", "1"), rec("4", "g3", "panic", "1"), rec("5", "g1", "ok", "1")}}
	resp, err := h(context.Background(), ev)
	b, _ := json.Marshal(resp)
	if err != nil || string(b) != `{"batchItemFailures":[{"itemIdentifier":"2"},{"itemIdentifier":"3"},{"itemIdentifier":"4"}]}` {
		t.Fatalf("response %s err %v", b, err)
	}
	if len(ran) != 4 {
		t.Fatalf("message 3 must not run behind a failure of its group, ran %v", ran)
	}
	empty, _ := h(context.Background(), SQSEvent{})
	if b, _ := json.Marshal(empty); string(b) != `{"batchItemFailures":[]}` {
		t.Fatalf("empty response %s", b)
	}
}

func TestDeadLettering(t *testing.T) {
	var dead []string
	o := SQSOptions{Queue: "q", MaxReceive: 3, OnDead: func(_ context.Context, d queue.Delivery, _ error) error {
		dead = append(dead, d.ID)
		return nil
	}}
	h := SQSHandler(func(_ context.Context, d queue.Delivery) error {
		if d.Kind == "perm" {
			return queue.Permanent(errors.New("no"))
		}
		return errors.New("flaky")
	}, o)
	resp, _ := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "perm", "1"), rec("b", "", "x", "2"), rec("c", "", "x", "3"),
		{MessageID: "d", Body: "{", Attributes: map[string]string{}}}})
	f := resp.BatchItemFailures
	if len(f) != 2 || f[0].ItemIdentifier != "b" || f[1].ItemIdentifier != "c" {
		t.Fatalf("failures %+v (permanent and malformed are acked as dead, the rest return to the queue)", f)
	}
	if len(dead) != 3 || dead[0] != "a" || dead[1] != "c" || dead[2] != "d" {
		t.Fatalf("dead %v", dead)
	}
}

func TestPermanentWithoutRecorderStaysFailed(t *testing.T) {
	h := SQSHandler(func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("no")) }, SQSOptions{Queue: "q"})
	resp, _ := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 1 {
		t.Fatal("a permanent error without a DLQ recorder must not be dropped")
	}
}

func TestDeadlineMargin(t *testing.T) {
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	ctx := clock.WithContext(context.Background(), clock.Fake(start))
	ctx, cancel := context.WithDeadline(ctx, start.Add(5*time.Second))
	defer cancel()
	var dl time.Time
	h := SQSHandler(func(c context.Context, _ queue.Delivery) error { dl, _ = c.Deadline(); return nil }, SQSOptions{Queue: "q"})
	resp, _ := h(ctx, SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 0 || !dl.Equal(start.Add(3*time.Second)) {
		t.Fatalf("deadline %v failures %v", dl, resp.BatchItemFailures)
	}
	short, cancel2 := context.WithDeadline(ctx, start.Add(time.Second))
	defer cancel2()
	resp, _ = h(short, SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 1 {
		t.Fatal("no time left: the record must go back to the queue unrun")
	}
}

func TestNackAndExtend(t *testing.T) {
	h := SQSHandler(func(_ context.Context, d queue.Delivery) error {
		if d.Extend(time.Minute) == nil {
			t.Error("Extend must be unsupported in Lambda")
		}
		return d.Nack(time.Second)
	}, SQSOptions{Queue: "q"})
	resp, _ := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 1 {
		t.Fatal("Nack without error must fail the record")
	}
}
