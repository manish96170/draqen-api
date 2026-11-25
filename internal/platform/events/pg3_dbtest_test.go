//go:build dbtest

package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// pollGaps polls like a sync reader: one statement, one snapshot; the highest id it sees must come with every smaller id.
func pollGaps(admin *pgx.Conn, stop <-chan struct{}, done chan<- struct{}, res *[2]int) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		default:
		}
		var seen []int64
		if err := admin.QueryRow(context.Background(), `SELECT coalesce(array_agg(DISTINCT sync_id ORDER BY sync_id), '{}') FROM outbox WHERE workspace_id = $1`, ws1).Scan(&seen); err != nil {
			continue
		}
		res[0]++
		for i, s := range seen {
			if s != seen[0]+int64(i) {
				res[1]++
				break
			}
		}
	}
}

func runWriters(t *testing.T, admin *pgx.Conn, d db.DB, hold func(i int) time.Duration) (polls, gaps int) {
	t.Helper()
	ctx := actorCtx(ws1)
	stop, done := make(chan struct{}), make(chan struct{})
	var res [2]int
	go pollGaps(admin, stop, done, &res)
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- writeOne(ctx, d, ws1, 2, hold(i)) }()
	}
	wg.Wait()
	close(stop)
	<-done
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	return res[0], res[1]
}

func TestPGCommitOrderProperty50Writers(t *testing.T) {
	admin, dsn := startPG(t)
	polls, gaps := runWriters(t, admin, openDB(t, dsn), func(i int) time.Duration { return time.Duration(i%7) * time.Millisecond })
	var n, distinct int
	var lo, hi int64
	_ = admin.QueryRow(context.Background(), "SELECT count(*), count(DISTINCT sync_id), min(sync_id), max(sync_id) FROM outbox WHERE workspace_id = $1", ws1).Scan(&n, &distinct, &lo, &hi)
	if n != 100 || distinct != 50 || lo != 1 || hi != 50 || gaps != 0 || polls == 0 {
		t.Fatalf("rows=%d ids=%d range=%d..%d gaps seen by the reader=%d in %d polls", n, distinct, lo, hi, gaps, polls)
	}
	t.Logf("50 concurrent writers: ids 1..50 gap-free, %d reader polls, 0 snapshots with a hole", polls)
}

// Negative control: with a sequence instead of the counter row the same poller does see holes, so the property above can fail.
func TestPGPropertyDetectsSequenceAllocation(t *testing.T) {
	admin, dsn := startPG(t)
	if _, err := admin.Exec(context.Background(), `CREATE SEQUENCE s; GRANT USAGE ON SEQUENCE s TO draqen_definer; CREATE OR REPLACE FUNCTION ops.next_sync_id(n int DEFAULT 1) RETURNS bigint LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $f$ SELECT nextval('public.s') $f$`); err != nil {
		t.Fatal(err)
	}
	_, gaps := runWriters(t, admin, openDB(t, dsn), func(i int) time.Duration { return time.Duration((50-i)%9) * 4 * time.Millisecond })
	if gaps == 0 {
		t.Fatal("the poller never saw a hole with sequence allocation: the property test cannot fail")
	}
	t.Logf("sequence allocation: poller saw %d snapshots with a hole", gaps)
}
