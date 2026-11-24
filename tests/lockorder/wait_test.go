//go:build dbtest

package lockorder

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// wait is the advisory barrier: it returns when reached closes, when the peer ended, or when the peer is observed blocked behind THIS side
// (me's backend pid is in pg_blocking_pids of the peer, so a peer waiting for a lock this transaction holds never stalls the pair).
// seen reports that observation.
func wait(ctx context.Context, pool *pgxpool.Pool, me, peer *side, reached <-chan struct{}, atSync bool) (seen bool, err error) {
	var syncCh <-chan struct{}
	if atSync {
		syncCh = peer.atSync
	}
	tick := time.NewTicker(2 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-reached:
			return false, nil
		case <-peer.done:
			return false, nil
		case <-syncCh: // the peer waits for this side to reach its own allocation: never wait for a later step
			return false, nil
		case <-ctx.Done():
			return false, ctx.Err()
		case <-tick.C:
			peerPid, myPid := peer.pid.Load(), me.pid.Load()
			if peerPid == 0 || myPid == 0 {
				continue
			}
			var blocked bool
			if err := pool.QueryRow(ctx, "SELECT $2::int = ANY(pg_blocking_pids($1::int))", peerPid, myPid).Scan(&blocked); err != nil {
				return false, err
			}
			if blocked {
				return true, nil
			}
		}
	}
}

func stepReached(peer *side, k int) <-chan struct{} {
	if k < len(peer.reached) {
		return peer.reached[k]
	}
	return nil
}
