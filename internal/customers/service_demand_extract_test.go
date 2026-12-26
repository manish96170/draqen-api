package customers

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func demandEnv(typ string, payload any, ent events.EntityRef) events.Envelope {
	b, _ := json.Marshal(payload)
	return events.Envelope{ID: uuid.New(), Type: typ, WorkspaceID: uuid.New(), Entity: ent, Payload: b}
}

func TestExtractDemandIsPure(t *testing.T) {
	s, d := uuid.New(), uuid.New()
	got, ok, err := ExtractDemand(demandEnv("issue.merged", map[string]any{"source_issue_id": s, "target_issue_id": d}, events.EntityRef{}))
	if err != nil || !ok || !got.Merge || got.Source != s || got.Target != d || len(got.Recompute) != 2 {
		t.Fatalf("%+v %v %v", got, ok, err)
	}
	mv, ok, err := ExtractDemand(demandEnv("issue.moved", map[string]any{}, events.EntityRef{Type: "issue", ID: s}))
	if err != nil || !ok || mv.Merge || len(mv.Recompute) != 1 || mv.Recompute[0] != s {
		t.Fatalf("%+v %v %v", mv, ok, err)
	}
	if _, ok, _ := ExtractDemand(demandEnv("issue.created", nil, events.EntityRef{})); ok {
		t.Fatal("other types are ignored")
	}
	for _, bad := range []map[string]any{{}, {"source_issue_id": s, "target_issue_id": s}, {"source_issue_id": "x"}} {
		if _, ok, err := ExtractDemand(demandEnv("issue.merged", bad, events.EntityRef{})); ok || err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

type fakeMoveEnq struct {
	got []DemandTouch
	err error
}

func (f *fakeMoveEnq) Enqueue(_ context.Context, _ uuid.UUID, t DemandTouch, _ string) error {
	f.got = append(f.got, t)
	return f.err
}

func TestDemandConsumerFailsClosedAndIsPermanentOnABadPayload(t *testing.T) {
	f := &fakeMoveEnq{}
	c := &DemandConsumer{Enqueue: f}
	s, d := uuid.New(), uuid.New()
	if err := c.Handle(context.Background(), demandEnv("issue.merged", map[string]any{"source_issue_id": s, "target_issue_id": d}, events.EntityRef{})); err != nil || len(f.got) != 1 {
		t.Fatalf("%v %d", err, len(f.got))
	}
	if err := c.Handle(context.Background(), demandEnv("issue.merged", map[string]any{}, events.EntityRef{})); !errors.Is(err, events.ErrPermanent) {
		t.Fatalf("got %v", err)
	}
	if err := (&DemandConsumer{}).Handle(context.Background(), demandEnv("issue.merged", map[string]any{"source_issue_id": s, "target_issue_id": d}, events.EntityRef{})); !errors.Is(err, ErrBadDemand) {
		t.Fatalf("no port must fail closed: %v", err)
	}
	f.err = errors.New("down")
	if err := c.Handle(context.Background(), demandEnv("issue.moved", map[string]any{}, events.EntityRef{Type: "issue", ID: s})); err == nil {
		t.Fatal("a port error must be returned so the delivery retries")
	}
	if (&DemandConsumer{}).Name() == "" || (&DemandConsumer{}).Queue() == "" {
		t.Fatal("name and queue")
	}
}
