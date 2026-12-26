package testkit

import (
	"context"
	"testing"
	"time"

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

func partitionCount(t *testing.T, cn *pgx.Conn, parent string) int {
	t.Helper()
	var n int
	if err := cn.QueryRow(context.Background(), `SELECT count(*) FROM pg_inherits WHERE inhparent = to_regclass($1::text)`, "public."+parent).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// F00-B97: BoundedOnly skips the tables that hold only their DEFAULT partition and still extends the bounded ones; the zero value creates for both.
func TestCreatorBoundedOnlySkipsDefaultOnlyFamilies(t *testing.T) {
	c := mustCluster(t)
	d := NewDB(t)
	ctx := context.Background()
	cn, err := pgx.Connect(ctx, c.migrateDSN(d.Name))
	if err != nil {
		t.Fatal("owner connection failed")
	}
	defer func() { _ = cn.Close(context.WithoutCancel(ctx)) }()
	const defaultOnly, bounded = "issue_events", "outbox"
	if n := partitionCount(t, cn, defaultOnly); n != 1 {
		t.Fatalf("%s has %d partitions on a fresh clone, want only its DEFAULT", defaultOnly, n)
	}
	boundedBefore := partitionCount(t, cn, bounded)
	later := clock.Fake(time.Now().UTC().AddDate(0, 6, 0))

	if _, err := (&partitions.Creator{Clock: later, DB: cn, BoundedOnly: true}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if n := partitionCount(t, cn, defaultOnly); n != 1 {
		t.Fatalf("BoundedOnly created partitions for the DEFAULT-only table %s: %d", defaultOnly, n)
	}
	boundedAfter := partitionCount(t, cn, bounded)
	if boundedAfter <= boundedBefore {
		t.Fatalf("BoundedOnly did not extend %s: %d before, %d after", bounded, boundedBefore, boundedAfter)
	}

	if _, err := (&partitions.Creator{Clock: later, DB: cn}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if n := partitionCount(t, cn, defaultOnly); n <= 1 {
		t.Fatalf("the zero value Creator left the DEFAULT-only table %s uncovered: %d", defaultOnly, n)
	}
}
