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
)

type fakeSQS struct {
	calls  []string
	sizes  []int
	bodies []string
	fail   map[string]BatchFailure
	err    error
}

func (f *fakeSQS) SendBatch(_ context.Context, url string, es []BatchEntry) (BatchResult, error) {
	f.calls = append(f.calls, url)
	f.sizes = append(f.sizes, len(es))
	var res BatchResult
	for _, e := range es {
		f.bodies = append(f.bodies, e.Body)
		if bf, ok := f.fail[e.DedupeID]; ok {
			bf.ID = e.ID
			res.Failed = append(res.Failed, bf)
		}
	}
	return res, f.err
}

var ws = uuid.MustParse("00000000-0000-0000-0000-000000000001")

func msg(q, dedupe string) Message {
	return Message{Queue: q, Kind: "event.dispatch", WorkspaceID: ws, Payload: []byte(`{"a":1}`), GroupKey: "g", DedupeKey: dedupe,
		Meta: Trace{RequestID: "r", ChainDepth: 2}}
}

func newQ(f *fakeSQS) Queue {
	return NewSQS(f, map[string]string{"a": "url-a", "b": "url-b"}, clock.Fake(time.Unix(0, 0)))
}

func TestSQSBatchesOfTenPerQueue(t *testing.T) {
	f := &fakeSQS{}
	var ms []Message
	for i := 0; i < 23; i++ {
		ms = append(ms, msg("a", "d"+strconv.Itoa(i)))
	}
	ms = append(ms, msg("b", "x"))
	if err := newQ(f).Publish(context.Background(), ms...); err != nil {
		t.Fatal(err)
	}
	if len(f.sizes) != 4 || f.sizes[0] != 10 || f.sizes[1] != 10 || f.sizes[2] != 3 || f.sizes[3] != 1 || f.calls[3] != "url-b" {
		t.Fatalf("batches %v to %v", f.sizes, f.calls)
	}
}

func TestSQSBodyRoundTrip(t *testing.T) {
	f := &fakeSQS{}
	m := msg("a", "dd")
	if err := newQ(f).Publish(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSQSBody("a", f.bodies[0], "g", "dd")
	if err != nil || got.Kind != m.Kind || got.WorkspaceID != ws || string(got.Payload) != `{"a":1}` || got.Meta != m.Meta || got.GroupKey != "g" || got.DedupeKey != "dd" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{"", "{", `{"v":2,"kind":"k"}`, `{"v":1}`} {
		if _, err := DecodeSQSBody("a", bad, "", ""); !errors.Is(err, ErrBadMessage) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSQSValidatesBeforeSending(t *testing.T) {
	big := msg("a", "1")
	big.Payload = []byte(`"` + strings.Repeat("x", MaxPayload) + `"`)
	late := msg("a", "2")
	late.Delay = 16 * time.Minute
	notJSON := msg("a", "3")
	notJSON.Payload = []byte("{")
	for name, bad := range map[string]Message{"oversize": big, "delay": late, "json": notJSON, "queue": msg("zz", "4"), "kind": {Queue: "a"}} {
		f := &fakeSQS{}
		err := newQ(f).Publish(context.Background(), msg("a", "ok"), bad)
		if !errors.Is(err, ErrBadMessage) || len(f.calls) != 0 {
			t.Errorf("%s: err %v calls %d", name, err, len(f.calls))
		}
	}
}

func TestSQSPartialFailures(t *testing.T) {
	f := &fakeSQS{fail: map[string]BatchFailure{"p": {Code: "InvalidParameterValue"}, "r": {Code: "ServiceUnavailable", Retryable: true}}}
	err := newQ(f).Publish(context.Background(), msg("a", "ok"), msg("a", "p"), msg("a", "r"))
	if err == nil || !errors.Is(err, ErrBadMessage) || !strings.Contains(err.Error(), "ServiceUnavailable") {
		t.Fatalf("both rejected entries must be reported: %v", err)
	}
	f = &fakeSQS{fail: map[string]BatchFailure{"r": {Code: "Throttled", Retryable: true}}}
	if err := newQ(f).Publish(context.Background(), msg("a", "r")); err == nil || errors.Is(err, ErrBadMessage) {
		t.Fatalf("a retryable rejection is not a bad message: %v", err)
	}
	f = &fakeSQS{err: errors.New("net")}
	if err := newQ(f).Publish(context.Background(), msg("a", "x")); err == nil {
		t.Fatal("transport error swallowed")
	}
}

func TestSQSSubscribeUnsupported(t *testing.T) {
	if err := newQ(&fakeSQS{}).Subscribe(context.Background(), "a", nil, SubOpts{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if err := NewSQS(nil, nil, nil).Publish(context.Background(), msg("a", "x")); err == nil {
		t.Fatal("nil client")
	}
}
