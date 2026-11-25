//go:build dbtest

package lockorder

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// beginChecked sets the workspace and the lock budget and proves the budget is in force; it returns the backend pid.
func beginChecked(ctx context.Context, tx pgx.Tx, ws string) (int32, error) {
	var pid int32
	var timeout string
	if err := tx.QueryRow(ctx, beginSQL, ws).Scan(&pid, new(bool), new(bool)); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, "SELECT current_setting('lock_timeout')").Scan(&timeout); err != nil {
		return 0, err
	}
	if timeout != lockTimeout {
		return 0, fmt.Errorf("lock_timeout is %q, the contract requires %q", timeout, lockTimeout)
	}
	return pid, nil
}

// runSteps executes the shape's statements in order with the pair barriers and returns the lock classes it ran.
func runSteps(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx, c *counts, me, peer *side, p params) ([]syncid.Class, error) {
	var ran []syncid.Class
	var err error
	for k, s := range me.shape.steps {
		if s.class == syncid.ClassSync {
			close(me.atSync)
			if !me.shape.lead {
				if _, err = wait(ctx, pool, me, peer, peer.atSync, false); err == nil && peer.shape.lead {
					_, err = wait(ctx, pool, me, peer, peer.held, false)
				}
				if err != nil {
					return ran, err
				}
			}
		}
		if err = s.run(ctx, tx, p); err != nil {
			return ran, err
		}
		ran = append(ran, s.class)
		close(me.reached[k])
		if s.class == syncid.ClassSync && me.shape.lead {
			close(me.held)
		}
		var seen bool
		if s.class == syncid.ClassSync { // hold the allocation until the peer is observed blocked behind it (or ended)
			seen, err = wait(ctx, pool, me, peer, nil, false)
			if seen {
				c.syncWaits.Add(1)
			}
		} else {
			seen, err = wait(ctx, pool, me, peer, stepReached(peer, k), true)
		}
		if err != nil {
			return ran, err
		}
		if seen {
			c.waits.Add(1)
		}
	}
	return ran, nil
}
