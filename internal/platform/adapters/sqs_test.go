package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func rec(id, group, kind, recv string) SQSMessage {
	attrs := map[string]string{"ApproximateReceiveCount": recv}
	if group != "" {
		attrs["MessageGroupId"] = "ws:" + group
		attrs["MessageDeduplicationId"] = "ws:d-" + id
	}
	body := fmt.Sprintf(`{"v":1,"kind":%q,"workspace_id":"00000000-0000-0000-0000-000000000001","payload":{"n":1},"group_key":%q,"dedupe_key":"d-%s","meta":{}}`,
		kind, group, id)
	arn := "arn:aws:sqs:eu-west-1:000000000000:q"
	if group != "" {
		arn += ".fifo"
	}
	return SQSMessage{MessageID: "sqs-" + id, Body: body, Attributes: attrs, EventSourceARN: arn}
}

func newH(t *testing.T, h queue.Handler, o SQSOptions) func(context.Context, SQSEvent) (SQSEventResponse, error) {
	t.Helper()
	if o.MaxReceive == 0 {
		o.MaxReceive = 5
	}
	if o.OnDead == nil {
		o.OnDead = func(context.Context, queue.Delivery, error) error { return nil }
	}
	f, err := SQSHandler(h, o)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func failures(r SQSEventResponse) string {
	b, _ := json.Marshal(r)
	return string(b)
}

func TestPartialBatchResponseFIFO(t *testing.T) {
	var ran []string
	h := newH(t, func(_ context.Context, d queue.Delivery) error {
		ran = append(ran, d.DedupeKey)
		switch d.Kind {
		case "bad":
			return errors.New("retry me")
		case "panic":
			panic("x")
		}
		if d.ID != "sqs-"+d.DedupeKey[2:] || d.Queue != "q-events" || d.Attempt != 1 || string(d.Payload) != `{"n":1}` {
			t.Errorf("delivery %+v", d)
		}
		return nil
	}, SQSOptions{Queue: "q-events"})
	ev := SQSEvent{Records: []SQSMessage{rec("1", "g1", "ok", "1"), rec("2", "g2", "bad", "1"), rec("3", "g2", "ok", "1"), rec("4", "g3", "panic", "1"), rec("5", "g1", "ok", "1")}}
	resp, err := h(context.Background(), ev)
	want := `{"batchItemFailures":[{"itemIdentifier":"sqs-2"},{"itemIdentifier":"sqs-3"},{"itemIdentifier":"sqs-4"}]}`
	if err != nil || failures(resp) != want || len(ran) != 4 {
		t.Fatalf("response %s err %v ran %v", failures(resp), err, ran)
	}
	empty, _ := h(context.Background(), SQSEvent{})
	if failures(empty) != `{"batchItemFailures":[]}` {
		t.Fatalf("empty response %s", failures(empty))
	}
}

func TestFIFOOptionWithoutARN(t *testing.T) {
	for _, fifo := range []bool{true, false} {
		ran := 0
		h := newH(t, func(context.Context, queue.Delivery) error { ran++; return errors.New("x") }, SQSOptions{Queue: "q", FIFO: fifo})
		a, b := rec("1", "g", "k", "1"), rec("2", "g", "k", "1")
		a.EventSourceARN, b.EventSourceARN = "", ""
		_, _ = h(context.Background(), SQSEvent{Records: []SQSMessage{a, b}})
		if want := map[bool]int{true: 1, false: 2}[fifo]; ran != want {
			t.Fatalf("FIFO=%v ran %d, want %d", fifo, ran, want)
		}
	}
}

func TestStandardQueueDoesNotSkipLogicalGroups(t *testing.T) {
	var ran int
	h := newH(t, func(_ context.Context, d queue.Delivery) error {
		ran++
		if d.Kind == "bad" {
			return errors.New("x")
		}
		if d.GroupKey != "g" || d.DedupeKey == "" {
			t.Errorf("standard queue lost its logical keys: %+v", d.Message)
		}
		return nil
	}, SQSOptions{Queue: "q"})
	a, b := rec("1", "g", "bad", "1"), rec("2", "g", "ok", "1")
	// a standard fair queue carries a MessageGroupId too, but its eventSourceARN has no .fifo suffix
	a.EventSourceARN, b.EventSourceARN = "arn:aws:sqs:eu-west-1:000000000000:fair", "arn:aws:sqs:eu-west-1:000000000000:fair"
	resp, _ := h(context.Background(), SQSEvent{Records: []SQSMessage{a, b}})
	if ran != 2 || failures(resp) != `{"batchItemFailures":[{"itemIdentifier":"sqs-1"}]}` {
		t.Fatalf("ran %d %s", ran, failures(resp))
	}
}

func TestDeadlineMarginAndNack(t *testing.T) {
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	ctx := clock.WithContext(context.Background(), clock.Fake(start))
	ctx, cancel := context.WithDeadline(ctx, start.Add(5*time.Second))
	defer cancel()
	var dl time.Time
	h := newH(t, func(c context.Context, d queue.Delivery) error {
		dl, _ = c.Deadline()
		if d.Extend(time.Minute) == nil || d.Nack(time.Second) == nil {
			t.Error("Extend and a delayed Nack are unsupported and must say so")
		}
		return nil
	}, SQSOptions{Queue: "q"})
	resp, _ := h(ctx, SQSEvent{Records: []SQSMessage{rec("a", "", "k", "1")}})
	if len(resp.BatchItemFailures) != 1 || !dl.Equal(start.Add(3*time.Second)) { // the delayed Nack marked it failed
		t.Fatalf("deadline %v failures %v", dl, resp.BatchItemFailures)
	}
}
