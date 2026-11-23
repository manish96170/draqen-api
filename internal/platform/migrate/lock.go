package migrate

import (
	"context"
	"time"
)

const lockSQL = `SELECT pg_try_advisory_lock(hashtext('draqen-migrate'))`

// Lock takes the session advisory lock with its own deadline (wait), polling so that a stuck holder cannot hang a deploy.
// The session lock needs the direct MigrateDSN connection (F00 8.6; a pooler would drop it).
func (s *PgStore) Lock(ctx context.Context, wait time.Duration) (func(), error) {
	if wait <= 0 {
		return nil, ErrLockTimeout
	}
	deadline := s.clk.Now().Add(wait)
	for {
		var ok bool
		if err := s.c.QueryRow(ctx, lockSQL).Scan(&ok); err != nil {
			return nil, err
		}
		if ok {
			return s.unlock, nil
		}
		if !s.clk.Now().Before(deadline) {
			return nil, ErrLockTimeout
		}
		if err := s.sleep(ctx, s.poll); err != nil {
			return nil, err
		}
	}
}

func (s *PgStore) unlock() {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 5*time.Second)
	defer cancel()
	_, _ = s.c.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('draqen-migrate'))`)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
