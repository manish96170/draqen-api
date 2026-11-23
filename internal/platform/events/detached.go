package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

const (
	// FailedMetric counts EmitDetached failures; its only dimension is the closed "code" list of failCode.
	FailedMetric = "events_detached_failed_total"
	dedupeTTL    = 10 * time.Second
	dedupeMax    = 4096
)

var (
	detachedTimeout = 500 * time.Millisecond
	errNoDB         = errors.New("events: detached emission needs a db.DB")
	errTimeout      = errors.New("events: detached emission timed out")
	dedupe          = &dedupeSet{seen: map[string]*dedupeEntry{}}
)

// EmitDetached writes ev in its own short transaction (F00 2.2, U40), for events outside a request transaction (F06 gate.failed). The
// transaction is separate from the caller's, so the caller's rollback leaves the event stored once. It uses a fresh Unit, so validation, audit
// before sync_id and the Seal lock order are those of Unit.Emit. It returns within 500 ms; the work is cancelled, not abandoned.
// ev.IdempotencyKey doubles as the dedupe key (unapproved: Event has no DedupeKey field and U12 is frozen): the same (workspace, type, key)
// is suppressed for 10 s. Failures are counted and logged (type and code only) and returned.
func EmitDetached(ctx context.Context, d db.DB, ev Event) error {
	if d == nil {
		return failDetached(ctx, ev, errNoDB)
	}
	cl, hit, err := dedupe.claim(ctx, ev)
	if err != nil {
		return failDetached(ctx, ev, err)
	}
	if hit {
		return nil
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("events: detached emission panicked")
			}
		}()
		done <- d.WithTx(wctx, db.TxOptions{}, func(c context.Context, tx db.Tx) error {
			return Begin(c, tx, UnitOpts{}).Emit(c, ev)
		})
	}()
	select {
	case err = <-done:
	case <-wctx.Done():
		err = errTimeout
	}
	dedupe.finish(ctx, cl, err == nil)
	if err != nil {
		return failDetached(ctx, ev, err)
	}
	return nil
}

// safeError carries only the failure code; cause is kept solely for the package's own sentinel errors, so foreign driver text never leaves.
type safeError struct {
	code  string
	cause error
}

func (e *safeError) Error() string { return "events: detached emission failed (" + e.code + ")" }
func (e *safeError) Unwrap() error { return e.cause }

func sentinel(err error) error {
	for _, s := range []error{errTimeout, context.DeadlineExceeded, ErrUnknownType, ErrNoCatalogue, ErrMissingIK, ErrForeignWorkspace,
		ErrNoTxContext, ErrInvalid, ErrAuditRequired, ErrNoPayloadV, errNoDB} {
		if errors.Is(err, s) {
			return s
		}
	}
	return nil
}

func failDetached(ctx context.Context, ev Event, err error) error {
	code, typ := failCode(err), "unknown"
	if c := depsFrom(ctx).Catalogue; c != nil {
		if _, ok := c(ev.Type); ok {
			typ = ev.Type
		}
	}
	if m := depsFrom(ctx).Metrics; m != nil {
		m.Count(ctx, FailedMetric, 1, obs.Dim{Key: "code", Value: code})
	}
	obs.Logger(ctx).Error("events: detached emission failed", "event_type", typ, "code", code)
	return &safeError{code: code, cause: sentinel(err)}
}

// failCode is a closed list: error text never reaches the log or a metric.
func failCode(err error) string {
	switch {
	case errors.Is(err, errTimeout), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrUnknownType), errors.Is(err, ErrNoCatalogue):
		return "unknown_type"
	case errors.Is(err, ErrMissingIK):
		return "missing_ik"
	case errors.Is(err, ErrForeignWorkspace), errors.Is(err, ErrNoTxContext):
		return "workspace"
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrAuditRequired), errors.Is(err, ErrNoPayloadV):
		return "invalid"
	case errors.Is(err, errNoDB):
		return "no_db"
	}
	return "db"
}
