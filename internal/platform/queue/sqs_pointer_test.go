package queue

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestDecodePointer(t *testing.T) {
	id := uuid.New()
	good := `{"v":1,"job_id":"` + id.String() + `"}`
	if got, err := DecodePointer([]byte(good)); err != nil || got != id {
		t.Fatalf("pointer: %v %v", got, err)
	}
	for name, p := range map[string]string{
		"empty": ``, "not json": `x`, "other version": `{"v":2,"job_id":"` + id.String() + `"}`, "no version": `{"job_id":"` + id.String() + `"}`,
		"no id": `{"v":1}`, "nil id": `{"v":1,"job_id":"00000000-0000-0000-0000-000000000000"}`, "not a uuid": `{"v":1,"job_id":"7"}`,
		"a payload field": `{"v":1,"job_id":"` + id.String() + `","payload":{"x":1}}`, "trailing value": good + ` {"v":1}`,
		"a real payload": `{"customer":"` + strings.Repeat("a", 300) + `"}`, "array": `[1]`,
	} {
		if _, err := DecodePointer([]byte(p)); !errors.Is(err, ErrBadPointer) || !errors.Is(err, ErrBadMessage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// fakeByID is a runner whose claimed row belongs to row: it hands the handler the Delivery of that row, as RunByID does.
type fakeByID struct {
	ids []uuid.UUID
	err error
	row uuid.UUID
}

func (f *fakeByID) RunByID(ctx context.Context, id uuid.UUID, h Handler) error {
	f.ids = append(f.ids, id)
	if err := h(ctx, Delivery{ID: id.String(), Message: Message{WorkspaceID: f.row}}); err != nil {
		return err
	}
	return f.err
}

// The handler runs what the pointer names and nothing else: the workspace, kind and id of the delivery are not read, and a message that is not a pointer is
// a permanent failure that reaches no runner.
func TestPointerHandlerUsesOnlyThePointer(t *testing.T) {
	id, boom := uuid.New(), errors.New("transient")
	f := &fakeByID{err: boom, row: uuid.New()}
	var ran uuid.UUID
	h := PointerHandler(f, func(_ context.Context, d Delivery) error { ran = d.WorkspaceID; return nil })
	d := Delivery{ID: "sqs-id", Message: Message{Kind: "other", WorkspaceID: uuid.New(), Payload: []byte(`{"v":1,"job_id":"` + id.String() + `"}`)}}
	if err := h(context.Background(), d); err != boom || len(f.ids) != 1 || f.ids[0] != id {
		t.Fatalf("err %v ids %v: the runner's error must come back and the id must be the pointer's", err, f.ids)
	}
	if ran != f.row {
		t.Fatalf("the handler ran for workspace %v, the claimed row's is %v: the message's workspace must not be used", ran, f.row)
	}
	d.Payload = []byte(`{"secret":"x"}`)
	if err := h(context.Background(), d); !IsPermanent(err) || len(f.ids) != 1 {
		t.Fatalf("a payload instead of a pointer: %v (runner called %d times)", err, len(f.ids))
	}
}
