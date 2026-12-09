//go:build dbtest

package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// TestQueueConformance runs the shared I49 queue suite (ports/conformance) against the Postgres adapter. One container serves every case;
// the factory empties the jobs table, because the suite stops every subscription before the next case starts.
func TestQueueConformance(t *testing.T) {
	admin, app, sys := startPG(t)
	conformance.RunQueue(t, func(t conformance.T) conformance.QueueSubject {
		if _, err := admin.Exec(context.Background(), `DELETE FROM jobs`); err != nil {
			t.Fatalf("reset jobs: %v", err)
		}
		clk := newClock()
		d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: app, SystemDSN: sys, PoolMax: 20,
			ConnectTimeout: 5 * time.Second}, clock.System())
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		t.Cleanup(d.Close)
		const lease = time.Minute
		q := queue.NewPostgresWith(d, clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: lease, ReapEvery: -1})
		return conformance.QueueSubject{
			Queue: q, Name: "jobs-bulk", Kind: "test.two", MaxAttempts: 2, Ordered: true, Dedupe: true, Advance: clk.Advance, Lease: lease,
			Expire: func(ctx context.Context, step time.Duration) error {
				clk.Advance(step)
				_, err := q.Reap(ctx)
				return err
			},
			Dead: func(ctx context.Context) (n int, err error) {
				err = admin.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE state = 'dead'`).Scan(&n)
				return n, err
			},
		}
	})
}
