package queue

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestFIFOStopsAfterFirstFailureOrUnknownOutcome(t *testing.T) {
	var ms []Message
	for i := 0; i < 25; i++ {
		ms = append(ms, msg("fifo", "g"+strconv.Itoa(i), "d"+strconv.Itoa(i)))
	}
	for name, f := range map[string]*fakeSQS{
		"unknown outcome":  {err: errors.New("timeout"), errAt: 1},
		"rejected entry":   {fail: map[string]BatchFailure{"d3": {Code: "Throttled", Retryable: true}}},
		"permanent reject": {fail: map[string]BatchFailure{"d3": {Code: "Invalid"}}},
	} {
		if err := newQ(f).Publish(context.Background(), ms...); err == nil || len(f.batches) != 1 {
			t.Errorf("%s: err %v batches %d (later batches must not overtake)", name, err, len(f.batches))
		}
	}
	ok := &fakeSQS{}
	if err := newQ(ok).Publish(context.Background(), ms...); err != nil || len(ok.batches) != 3 {
		t.Fatalf("%v %d", err, len(ok.batches))
	}
}

func TestFIFOOneEntryPerGroupPerBatch(t *testing.T) {
	f := &fakeSQS{}
	ms := []Message{msg("fifo", "a", "1"), msg("fifo", "a", "2"), msg("fifo", "b", "3"), msg("fifo", "a", "4")}
	if err := newQ(f).Publish(context.Background(), ms...); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, b := range f.batches {
		seen := map[string]bool{}
		for _, e := range b {
			if seen[e.GroupID] {
				t.Fatalf("group %s twice in one batch", e.GroupID)
			}
			seen[e.GroupID] = true
			order = append(order, e.DedupeID[len(e.DedupeID)-1:])
		}
	}
	if len(f.batches) != 3 || strings.Join(order, "") != "1324" {
		t.Fatalf("batches %d order %v", len(f.batches), order)
	}
}

func TestFIFOIdsAreScopedByWorkspaceAndBodyCarriesLogicalKeys(t *testing.T) {
	f := &fakeSQS{}
	other := msg("fifo", "g", "dd")
	other.WorkspaceID = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	if err := newQ(f).Publish(context.Background(), msg("fifo", "g", "dd"), other); err != nil {
		t.Fatal(err)
	}
	a, b := f.batches[0][0], f.batches[1][0] // same group: one entry per batch
	if a.DedupeID == b.DedupeID || a.GroupID == b.GroupID || !strings.HasPrefix(a.DedupeID, ws.String()+":") {
		t.Fatalf("ids are not scoped: %+v %+v", a, b)
	}
	got, id, err := DecodeSQSBody("fifo", a.Body)
	if err != nil || got.GroupKey != "g" || got.DedupeKey != "dd" || got.WorkspaceID != ws || id == uuid.Nil {
		t.Fatalf("%+v %v", got, err)
	}
	long := msg("fifo", "g", strings.Repeat("x", 200)+" with space")
	f2 := &fakeSQS{}
	if err := newQ(f2).Publish(context.Background(), long); err != nil || len(f2.batches[0][0].DedupeID) > 128 || !strings.HasPrefix(f2.batches[0][0].DedupeID, "h:") {
		t.Fatalf("long or odd key: %v %q", err, f2.batches[0][0].DedupeID)
	}
}

func TestValidatesBeforeSending(t *testing.T) {
	big := msg("std", "", "1")
	big.Payload = []byte(`"` + strings.Repeat("x", MaxPayload) + `"`)
	late := msg("std", "", "2")
	late.Delay = 16 * time.Minute
	notJSON := msg("std", "", "3")
	notJSON.Payload = []byte("{")
	fifoDelay := msg("fifo", "g", "5")
	fifoDelay.Delay = time.Second
	for name, bad := range map[string]Message{"oversize": big, "delay": late, "json": notJSON, "queue": msg("zz", "", "4"), "kind": {Queue: "std"},
		"fifo no group": msg("fifo", "", "6"), "fifo no dedupe": msg("fifo", "g", ""), "fifo delay": fifoDelay} {
		f := &fakeSQS{}
		err := newQ(f).Publish(context.Background(), msg("std", "", "ok"), bad)
		if !errors.Is(err, ErrBadMessage) || len(f.urls) != 0 {
			t.Errorf("%s: err %v calls %d", name, err, len(f.urls))
		}
	}
}
