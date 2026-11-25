package db

import (
	"context"
	"errors"
	"sync"
)

// rolesCheck is the once-per-process catalog audit. wait is closed by the goroutine that runs it, so a waiter selects on its own ctx
// instead of blocking on a lock held through a slow query.
type rolesCheck struct {
	mu   sync.Mutex
	done bool
	err  error
	wait chan struct{}
}

// ready runs AssertRoles once per process; a definitive answer (pass or violation) is cached, a transient error is retried next time.
func (d *impl) ready(ctx context.Context) error {
	if d.cfg.Profile == ProfileMigrate {
		return nil
	}
	r := &d.roles
	for {
		r.mu.Lock()
		if r.done {
			err := r.err
			r.mu.Unlock()
			return err
		}
		if w := r.wait; w != nil {
			r.mu.Unlock()
			select {
			case <-w:
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		w := make(chan struct{})
		r.wait = w
		r.mu.Unlock()
		err := d.auditRoles(ctx)
		r.mu.Lock()
		if err == nil || errors.Is(err, ErrRoleViolation) {
			r.done, r.err = true, err
		}
		r.wait = nil
		close(w)
		r.mu.Unlock()
		return err
	}
}

func (d *impl) auditRoles(ctx context.Context) error {
	q, err := d.primary.querier(ctx)
	if err == nil {
		if err = AssertRoles(ctx, q); err == nil && d.graphAudit != nil {
			err = d.graphAudit(ctx, q)
		}
		err = sanitize(err)
	}
	return err
}
