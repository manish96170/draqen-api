package queue

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// fakeSQS accepts entries unless their dedupe key (or, on a standard queue, their body) is listed in fail. A listed entry is rejected
// while the others of the same batch are accepted, like a real partial acceptance.
type fakeSQS struct {
	urls    []string
	batches [][]BatchEntry
	fail    map[string]BatchFailure
	err     error
	errAt   int // 1-based call that returns err (0 = every call when err is set)
}

func (f *fakeSQS) SendBatch(_ context.Context, url string, es []BatchEntry) (BatchResult, error) {
	f.urls = append(f.urls, url)
	f.batches = append(f.batches, es)
	if f.err != nil && (f.errAt == 0 || f.errAt == len(f.urls)) {
		return BatchResult{}, f.err
	}
	var res BatchResult
	for _, e := range es {
		key := e.DedupeID
		if key == "" {
			key = e.Body
		}
		for k, bf := range f.fail {
			if strings.Contains(key, k) {
				bf.ID = e.ID
				res.Failed = append(res.Failed, bf)
			}
		}
	}
	return res, nil
}

var ws = uuid.MustParse("00000000-0000-0000-0000-000000000001")

func msg(q, group, dedupe string) Message {
	return Message{Queue: q, Kind: "event.dispatch", WorkspaceID: ws, Payload: []byte(`{"a":1}`), GroupKey: group, DedupeKey: dedupe,
		Meta: Trace{RequestID: "r", ChainDepth: 2}}
}

func newQ(f *fakeSQS) Queue {
	return NewSQS(f, map[string]string{"std": "url-std", "fifo": "url-fifo.fifo", "fifo2": "url-two.fifo"}, clock.Fake(time.Unix(0, 0)))
}

func TestStandardBatchesOfTenAndKeepsGoing(t *testing.T) {
	f := &fakeSQS{err: errors.New("net"), errAt: 1}
	var ms []Message
	for i := 0; i < 23; i++ {
		ms = append(ms, msg("std", "g", "d"+strconv.Itoa(i)))
	}
	err := newQ(f).Publish(context.Background(), ms...)
	if err == nil || len(f.batches) != 3 || len(f.batches[0]) != 10 || len(f.batches[2]) != 3 {
		t.Fatalf("a standard queue sends every batch and reports the failure: %v %d", err, len(f.batches))
	}
	for _, e := range f.batches[0] {
		if e.GroupID != "" || e.DedupeID != "" {
			t.Fatalf("a standard queue entry carries a group or dedupe id: %+v", e)
		}
	}
}

func TestStandardQueueRoundTripsKeysAndLogicalID(t *testing.T) {
	f := &fakeSQS{}
	m := msg("std", "grp", "dd")
	if err := newQ(f).Publish(context.Background(), m, m); err != nil {
		t.Fatal(err)
	}
	e1, e2 := f.batches[0][0], f.batches[0][1]
	got, id1, err := DecodeSQSBody("std", e1.Body)
	if err != nil || got.GroupKey != "grp" || got.DedupeKey != "dd" || string(got.Payload) != `{"a":1}` || got.Meta != m.Meta || got.Queue != "std" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, id2, _ := DecodeSQSBody("std", e2.Body); id1 != id2 {
		t.Fatal("a republish with the same dedupe key must keep the logical id")
	}
	a, b := msg("std", "", ""), msg("std", "", "")
	f = &fakeSQS{}
	_ = newQ(f).Publish(context.Background(), a, b)
	_, x, _ := DecodeSQSBody("std", f.batches[0][0].Body)
	_, y, _ := DecodeSQSBody("std", f.batches[0][1].Body)
	if x == y {
		t.Fatal("messages without a dedupe key need distinct ids")
	}
	for _, bad := range []string{"", "{", `{"v":2,"kind":"k"}`, `{"v":1,"kind":"k"}`} {
		if _, _, err := DecodeSQSBody("std", bad); !errors.Is(err, ErrBadMessage) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPartialFailuresOnStandard(t *testing.T) {
	f := &fakeSQS{fail: map[string]BatchFailure{"\"dedupe_key\":\"p\"": {Code: "InvalidParameterValue"}, "\"dedupe_key\":\"r\"": {Code: "ServiceUnavailable", Retryable: true}}}
	err := newQ(f).Publish(context.Background(), msg("std", "", "ok"), msg("std", "", "p"), msg("std", "", "r"))
	if err == nil || !errors.Is(err, ErrBadMessage) || !strings.Contains(err.Error(), "ServiceUnavailable") {
		t.Fatalf("both rejected entries must be reported: %v", err)
	}
	f = &fakeSQS{fail: map[string]BatchFailure{"\"dedupe_key\":\"r\"": {Code: "Throttled", Retryable: true}}}
	if err := newQ(f).Publish(context.Background(), msg("std", "", "r")); err == nil || errors.Is(err, ErrBadMessage) {
		t.Fatalf("a retryable rejection is not a bad message: %v", err)
	}
}

func TestRefusedInsideATransaction(t *testing.T) {
	f := &fakeSQS{}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws})
	if err := newQ(f).Publish(ctx, msg("std", "", "x")); !errors.Is(err, ErrInTransaction) || len(f.urls) != 0 {
		t.Fatalf("err %v", err)
	}
}

func TestSubscribeUnsupportedAndNilClient(t *testing.T) {
	if err := newQ(&fakeSQS{}).Subscribe(context.Background(), "std", nil, SubOpts{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if err := NewSQS(nil, nil, nil).Publish(context.Background(), msg("std", "", "x")); err == nil {
		t.Fatal("nil client")
	}
}
