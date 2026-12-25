package testkit

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// F00-B97: the files alone leave the daily tables without a partition after the bootstrap window (2026-12-23). The template runs the creator after the files, like
// migrate.Up does in a deploy, so a clone has a partition for the instant it was built and the horizon ahead of it. The check reads the same clock the template used.
func TestCloneHasPartitionsAheadOfNow(t *testing.T) {
	c := mustCluster(t)
	d := NewDB(t)
	ctx := context.Background()
	cn, err := pgx.Connect(ctx, c.migrateDSN(d.Name))
	if err != nil {
		t.Fatal("owner connection failed")
	}
	defer func() { _ = cn.Close(context.WithoutCancel(ctx)) }()
	cs, err := partitions.Coverage(ctx, cn, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	daily := 0
	for _, cv := range cs {
		if cv.Period != partitions.Daily {
			continue
		}
		daily++
		if cv.Low() || cv.Days < partitions.PreCreateDays-1 {
			t.Fatalf("%s has %d days of partitions ahead, want about %d", cv.Parent, cv.Days, partitions.PreCreateDays)
		}
	}
	if daily < 2 {
		t.Fatalf("daily tables seen = %d, want outbox and consumer_inbox", daily)
	}
}
