package queue

import (
	"errors"
	"time"
)

// MaxPayload is the payload bound of F00 2.2: larger bodies travel as an S3 pointer, which the Postgres adapter does not create (U15).
const MaxPayload = 64 << 10

var (
	ErrLeaseLost  = errors.New("queue: the claim is no longer held (re-queued, finished or taken over)")
	ErrBadMessage = errors.New("queue: invalid message")
)

type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent marks an error as non-retryable: the delivery is acked as dead and recorded in the DLQ. A nil err stays nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err}
}

// IsPermanent reports whether err, or an error it wraps, was marked by Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}

// Backoff is the retry delay after attempt (1-based): base doubled per attempt, capped at one hour (F00 8.9, jobs-and-schedulers G13).
func Backoff(base time.Duration, attempt int) time.Duration {
	const limit = time.Hour
	if base <= 0 || attempt < 1 {
		return 0
	}
	d := base
	for i := 1; i < attempt; i++ {
		if d >= limit/2 {
			return limit
		}
		d *= 2
	}
	return min(d, limit)
}

type deferral struct{ until time.Time }

func (d deferral) Error() string { return "queue: deferred" }

// Defer is the handler result "not now, and this attempt does not count": the job goes back to queued with run_at = until and the attempt the
// claim charged is returned. It is fenced by the claim token (a stale worker gets ErrLeaseLost and changes nothing) and works for the Postgres
// claim and the SQS pointer path. until is raised to now + MinDefer, and a job whose deferrals reach DefaultMaxDeferAge after its creation (see
// PGConfig.MaxDeferAge) is settled as an ordinary failure instead. A Permanent error wins over Defer when both are wrapped.
func Defer(until time.Time) error { return deferral{until} }

// DeferredUntil reports whether err, or an error it wraps, was made by Defer, and the requested time.
func DeferredUntil(err error) (time.Time, bool) {
	var d deferral
	if errors.As(err, &d) {
		return d.until, true
	}
	return time.Time{}, false
}
