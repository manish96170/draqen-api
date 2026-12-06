package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func newFIFO(t *testing.T, f SQSAPI) *SQSFIFO {
	t.Helper()
	q, err := NewSQSFIFO(f, map[string]string{"fifo": "u.fifo"}, clock.Fake(time.Unix(0, 0)))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestSQSFIFORefusesAStandardQueue(t *testing.T) {
	if _, err := NewSQSFIFO(&fakeSQS{}, map[string]string{"fifo": "u.fifo", "std": "u-standard"}, clock.Fake(time.Unix(0, 0))); !errors.Is(err, ErrNotFIFO) {
		t.Fatalf("a standard queue URL must be refused: %v", err)
	}
}

func TestPublishAckedReportsEveryMessage(t *testing.T) {
	f := &fakeSQS{}
	ms := []Message{msg("fifo", "a", "1"), msg("fifo", "b", "2"), msg("fifo", "c", "3")}
	got, err := newFIFO(t, f).PublishAcked(context.Background(), ms...)
	if err != nil || len(got) != 3 || !got[0] || !got[1] || !got[2] {
		t.Fatalf("%v %v", got, err)
	}
}

// A partial batch failure: the rejected entry and the entries that were never attempted are not acked, the accepted ones are.
func TestPublishAckedPartialBatchFailure(t *testing.T) {
	f := &fakeSQS{fail: map[string]BatchFailure{"2": {Code: "Throttled", Retryable: true}}}
	var ms []Message
	for _, d := range []string{"1", "2", "3"} {
		ms = append(ms, msg("fifo", "g"+d, d))
	}
	ms = append(ms, msg("fifo", "g1", "4")) // second message of group g1: lands in the second batch, which is never attempted
	got, err := newFIFO(t, f).PublishAcked(context.Background(), ms...)
	var pe *PublishError
	if !errors.As(err, &pe) || len(got) != 4 || !got[0] || got[1] || !got[2] || got[3] {
		t.Fatalf("acked %v err %v", got, err)
	}
}

func TestPublishAckedUnknownOutcomeAcksNothingOfTheBatch(t *testing.T) {
	f := &fakeSQS{err: errors.New("timeout")}
	got, err := newFIFO(t, f).PublishAcked(context.Background(), msg("fifo", "a", "1"), msg("fifo", "b", "2"))
	if err == nil || got[0] || got[1] {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := newFIFO(t, f).PublishAcked(context.Background(), Message{Queue: "nope", Kind: "k"}); err == nil {
		t.Fatal("a bad message is an error and acks nothing")
	}
}

// The dedupe id is a pure function of the workspace and the dedupe key: a resend carries the same id, two workspaces never share one.
func TestDedupeIDIsStableAndWorkspaceNamespaced(t *testing.T) {
	a := msg("fifo", "g", "ev:q")
	b := a
	b.WorkspaceID = uuid.New()
	first := DedupeID(a)
	if DedupeID(a) != first || first == DedupeID(b) {
		t.Fatal("dedupe id must be stable per workspace and differ across workspaces")
	}
	f := &dedupFIFO{clk: clock.Fake(time.Unix(0, 0)), seen: map[string]time.Time{}}
	q := newFIFO(t, f)
	for i := 0; i < 2; i++ {
		if _, err := q.PublishAcked(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	if f.delivered != 1 || len(f.seen) != 1 {
		t.Fatalf("a resend inside the window must be one delivery: %d", f.delivered)
	}
	if _, ok := f.seen[DedupeID(a)]; !ok {
		t.Fatal("the entry must carry DedupeID")
	}
}
