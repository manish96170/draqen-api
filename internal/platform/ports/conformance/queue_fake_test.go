package conformance

import (
	"testing"
	"time"
)

func fakeQueueFactory(brk string) Factory[QueueSubject] {
	return func(T) QueueSubject { return newFakeQueue(brk).subject() }
}

func TestQueueFake(t *testing.T) { RunQueue(t, fakeQueueFactory("")) }

func TestQueueFakeWithoutOptionalCaps(t *testing.T) {
	RunQueue(t, func(T) QueueSubject {
		s := newFakeQueue("").subject()
		s.Ordered, s.Dedupe, s.Advance, s.Expire, s.Dead = false, false, nil, nil, nil
		return s
	})
}

// TestMutationQueue runs the suite against a queue with one deliberate defect and requires the named case to fail.
func TestMutationQueue(t *testing.T) {
	defer func(w, q time.Duration) { queueWait, queueQuiet = w, q }(queueWait, queueQuiet)
	queueWait, queueQuiet = 300*time.Millisecond, 30*time.Millisecond
	for brk, want := range map[string]string{
		"accepts invalid":          "invalid messages and handlers are refused",
		"ignores dedupe":           "a dedupe key enqueues once per workspace",
		"dedupe across workspaces": "a dedupe key enqueues once per workspace",
		"ignores delay":            "a delayed message waits for the clock",
		"ignores group":            "a group key delivers one at a time in publish order",
		"group order":              "a group key delivers one at a time in publish order",
		"ack requeues":             "an acknowledged message is not delivered again",
		"no backoff":               "a handler error is a nack that waits for its backoff",
		"permanent is retried":     "a permanent error dead-letters without a retry",
		"unbounded attempts":       "attempts are bounded and the last nack dead-letters",
		"stale ack accepted":       "an unacknowledged delivery returns after its visibility timeout",
		"extend ignored":           "extend keeps a delivery past the original timeout",
	} {
		t.Run(brk, func(t *testing.T) {
			rr := newRecRunner(t)
			execute[QueueSubject](rr, fakeQueueFactory(brk), QueueSubject.caps, queueCases())
			rr.mustFail(want)
		})
	}
}
