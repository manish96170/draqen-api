package adapters

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type capture struct{ bodies []string }

func (c *capture) SendBatch(_ context.Context, _ string, es []queue.BatchEntry) (queue.BatchResult, error) {
	for _, e := range es {
		c.bodies = append(c.bodies, e.Body)
	}
	return queue.BatchResult{}, nil
}

// pointerBody is the body of a job message exactly as the tick-jobs republisher publishes it through the SQS adapter.
func pointerBody(t *testing.T, id uuid.UUID) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"v": 1, "job_id": id.String()})
	c := &capture{}
	q := queue.NewSQS(c, map[string]string{"jobs-bulk": "https://sqs.local/1/dq-dev-jobs-bulk.fifo"}, clock.System())
	if err := q.Publish(context.Background(), queue.Message{Queue: "jobs-bulk", Kind: "test.noop", WorkspaceID: uuid.New(), Payload: payload, GroupKey: id.String(), DedupeKey: id.String()}); err != nil {
		t.Fatal(err)
	}
	return c.bodies[0]
}

type pointerRunner struct {
	mu   sync.Mutex
	ran  []uuid.UUID
	errs map[uuid.UUID]error
}

func (p *pointerRunner) RunByID(_ context.Context, id uuid.UUID, _ queue.Handler) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ran = append(p.ran, id)
	return p.errs[id]
}

// The pointer path through the SQS adapter: a settled job (also a duplicate, canceled or unknown one) is acked, a job that must come back is a batch item
// failure, a message that is not a pointer is a batch item failure and runs nothing, and a message that carries a payload runs nothing.
func TestSQSPointerBatchItemFailures(t *testing.T) {
	ok, retry, dup := uuid.New(), uuid.New(), uuid.New()
	pr := &pointerRunner{errs: map[uuid.UUID]error{retry: queue.ErrNotReady}}
	h, err := SQSHandler(queue.PointerHandler(pr, nil), SQSOptions{Queue: "jobs-bulk", MaxReceive: 5, OnDead: func(context.Context, queue.Delivery, error) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	rec := func(id, body string) SQSMessage {
		return SQSMessage{MessageID: id, Body: body, Attributes: map[string]string{"ApproximateReceiveCount": "1"}}
	}
	bad := strings.Replace(pointerBody(t, ok), `"job_id"`, `"payload":{"x":1},"job_id"`, 1)
	resp, err := h(context.Background(), SQSEvent{Records: []SQSMessage{rec("m-ok", pointerBody(t, ok)), rec("m-retry", pointerBody(t, retry)),
		rec("m-dup", pointerBody(t, dup)), rec("m-dup2", pointerBody(t, dup)), rec("m-garbage", `not json`), rec("m-payload", `{"v":1,"kind":"x","workspace_id":"`+uuid.NewString()+`","payload":{"secret":"s"},"meta":{}}`),
		rec("m-extra", bad)}})
	if err != nil {
		t.Fatal(err)
	}
	var failed []string
	for _, f := range resp.BatchItemFailures {
		failed = append(failed, f.ItemIdentifier)
	}
	if strings.Join(failed, ",") != "m-retry,m-garbage,m-payload,m-extra" {
		t.Fatalf("batch item failures %v", failed)
	}
	if len(pr.ran) != 4 || pr.ran[0] != ok || pr.ran[1] != retry || pr.ran[2] != dup || pr.ran[3] != dup {
		t.Fatalf("the runner got %v: only valid pointers reach it", pr.ran)
	}
}
