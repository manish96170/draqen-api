package partitions

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// CREATE TABLE ... PARTITION OF takes ACCESS EXCLUSIVE on the parent (and on the DEFAULT partition, which it scans), so every new statement on the table queues behind
// it while a long transaction holds a lock. The DDL transaction therefore runs under a lock_timeout of its own (default 2 s, at most 30 s): a lock not granted in time is
// a clean failure (55P03), retried a few times with a jittered back-off, then reported as ErrLockTimeout. Writers wait at most LockTimeout behind the creator.
// ATTACH PARTITION (SHARE UPDATE EXCLUSIVE on the parent) was not chosen: it still locks and scans the DEFAULT partition, and a CREATE TABLE ... LIKE copy does not
// reproduce the parent's indexes, constraints and triggers as exactly as PARTITION OF does.
const (
	defaultLockTimeout = 2 * time.Second
	maxLockTimeout     = 30 * time.Second
	defaultAttempts    = 3
	maxAttempts        = 5
	backoffBase        = 200 * time.Millisecond
)

func (c *Creator) lockTimeout() time.Duration {
	switch {
	case c.LockTimeout <= 0:
		return defaultLockTimeout
	case c.LockTimeout > maxLockTimeout:
		return maxLockTimeout
	}
	return c.LockTimeout
}

func (c *Creator) attempts() int {
	switch {
	case c.Attempts <= 0:
		return defaultAttempts
	case c.Attempts > maxAttempts:
		return maxAttempts
	}
	return c.Attempts
}

func (c *Creator) pause(ctx context.Context, attempt int) error {
	j := clock.Jitter
	if c.Jitter != nil {
		j = c.Jitter
	}
	d := time.Duration(float64(backoffBase*time.Duration(attempt)) * (0.5 + j()))
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func isLockTimeout(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "55P03"
}

// lockSQL returns the statement that bounds lock waits in the DDL transaction: a plain SET inside the transaction, undone by the rollback or by resetSQL.
func lockMillis(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }

// one creates one partition; made is false when it already existed. A lock timeout is retried, then ErrLockTimeout.
func (c *Creator) one(ctx context.Context, t Table, sp Span) (made bool, err error) {
	for attempt := 1; ; attempt++ {
		made, err = c.once(ctx, t, sp)
		if !isLockTimeout(err) {
			return made, err
		}
		if attempt >= c.attempts() {
			return false, &Coded{Code: ErrLockTimeout.Code, Msg: fmt.Sprintf("%s: no lock on %s in %v after %d attempts", sp.Name, t.Parent, c.lockTimeout(), attempt), Cause: err}
		}
		if perr := c.pause(ctx, attempt); perr != nil {
			return false, perr
		}
	}
}
