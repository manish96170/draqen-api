package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	defaultRetry   = 2
	txBackoffBase  = 20 * time.Millisecond
	wakeBackoff    = 200 * time.Millisecond
	transportLimit = 1
)

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// isSerialization: 40001 and 40P01 mean the server rolled the transaction back, so fn may safely run again.
func isSerialization(err error) bool {
	c := sqlState(err)
	return c == "40001" || c == "40P01"
}

// isTransport is the whole-transaction retry list of F00 2.2: 08006, 08003, 57P01, 57P03, 53300, plus pooler errors on neon only.
func isTransport(m Mode, err error) bool {
	switch sqlState(err) {
	case "08006", "08003", "57P01", "57P03", "53300":
		return true
	}
	if m != ModeNeon || err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "server closed") || strings.Contains(s, "query_wait_timeout")
}

// isWake: a failed connect, or 57P03/08006, before the first statement of the request ran (neon scale-to-zero wake).
func isWake(err error) bool {
	if c := sqlState(err); c != "" {
		return c == "57P03" || c == "08006"
	}
	var ce *ConnectError
	return errors.As(err, &ce)
}

// retryBudget: Retry 0 means the default (2 for read-write, 0 for System and read-only), a negative value disables retries.
func retryBudget(o TxOptions) int {
	switch {
	case o.Retry < 0:
		return 0
	case o.Retry > 0:
		return o.Retry
	case o.System || o.ReadOnly:
		return 0
	}
	return defaultRetry
}

// backoff is full jitter: uniform in [0, base<<shift).
func (d *impl) backoff(base time.Duration, shift int) time.Duration {
	return time.Duration(d.rnd() * float64(base<<shift))
}

func (d *impl) wait(ctx context.Context, dur time.Duration) error {
	if d.sleep != nil {
		return d.sleep(ctx, dur)
	}
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// begin acquires and begins, retrying only connect-class failures (neon wake) before any statement of the request ran.
func (d *impl) begin(ctx context.Context, p txPlan) (pgx.Tx, error) {
	for i := 0; ; i++ {
		bctx, cancel := context.WithTimeout(ctx, d.slotBudget(p.pool))
		err := d.ready(bctx)
		var tx pgx.Tx
		if err == nil {
			tx, err = p.pool.begin(bctx, p.txo)
		}
		cancel()
		if err == nil {
			return tx, nil
		}
		if i >= d.cfg.WakeRetries || !isWake(err) || ctx.Err() != nil {
			return nil, err
		}
		d.wakeRetries.Add(1)
		if d.wait(ctx, d.backoff(wakeBackoff, i)) != nil {
			return nil, err
		}
	}
}

// slotBudget bounds the wait for a pool slot to AcquireTimeout; ConnectTimeout (the dial of a cold or waking connection) is added only
// while the pool can still open a connection, so an exhausted pool never waits longer than AcquireTimeout (F00 2.2).
func (d *impl) slotBudget(p pool) time.Duration {
	s := p.stat()
	if s.Idle == 0 && s.Idle+s.InUse < s.Max {
		return d.cfg.AcquireTimeout + d.cfg.ConnectTimeout
	}
	return d.cfg.AcquireTimeout
}
