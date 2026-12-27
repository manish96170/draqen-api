//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/partitions"
	"github.com/manish96170/draqen-api/internal/platform/partitions/gate"
)

// The migration starts the counter from the catalog: it is applied here AFTER rows were written to two DEFAULT partitions (the run of every earlier migration).
func TestU67GateStartsFromTheDefaultPartitionsAsTheyAre(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20260101000820_", "20261210020100_", "20261210020200_", "20261210020300_", "20261210020400_", "20261210050", "20261211045900_", "20261211050000_", "2026121006", "2026121008", "2026121012", "2026121013", "20261212090000_", "20261213120000_fk_", "20261212120", "20261214120", "20261215120", "20261217120", "20261219120", "20261217130", "20261221120000_", "20261223130000_", "20261224130000_", "20261225130000_", "20261226010000_", "20261226120", "20261227120")) // the F00-U108 files and the late guards insert into partition_gate; the config files (F03-37) need gate_types of the second, the issues files (F04-U50) partition_gate
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	if err := u67Insert(e, t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`INSERT INTO consumer_inbox (consumer, event_id, workspace_id, processed_at) VALUES ('c', gen_random_uuid(), gen_random_uuid(), '2031-01-01 00:00+00')`,
		`DELETE FROM consumer_inbox_default`} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.mig = nil
	e.migrateUp(t)
	want := map[string]string{"outbox": "block", "consumer_inbox": "block", "change_log": "open", "audit_log": "open", "audit_payloads": "open"}
	for parent, state := range want {
		if rows, got := u67Gate(t, e, parent); got != state || (state == "block") != (rows > 0) {
			t.Errorf("%s starts %s with %d rows, want %s", parent, got, rows, state)
		}
	}
	if err := u67Check(t, e, "draqen_app", "outbox"); !errors.Is(err, gate.ErrMaintenance) {
		t.Fatalf("a table with a row in its DEFAULT partition reads open: %v", err)
	}
	if _, err := su.Exec(ctx, `DELETE FROM outbox_default`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `TRUNCATE consumer_inbox_default`); err != nil {
		t.Fatalf("the owner cannot clear an emptied DEFAULT partition: %v", err)
	}
	if err := u67Check(t, e, "draqen_app"); err != nil {
		t.Fatalf("the gate did not clear: %v", err)
	}
}

func TestU67LockContentionFailsFastAndDoesNotBlockWritersLong(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	holder, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `LOCK TABLE audit_log IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	cr := u67Creator(e, t, "draqen_migrate", u67Now)
	cr.LockTimeout, cr.Attempts = 300*time.Millisecond, 2
	cr.Jitter = func() float64 { return 0 }
	var slept int
	cr.Sleep = func(context.Context, time.Duration) error { slept++; return nil }
	var wg sync.WaitGroup
	var res partitions.Result
	var runErr error
	started := time.Now()
	wg.Add(1)
	go func() { defer wg.Done(); res, runErr = cr.Run(ctx) }()
	time.Sleep(100 * time.Millisecond)
	w, err := pgx.Connect(ctx, e.dsn("postgres", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close(ctx) }()
	wstart := time.Now()
	var n int
	if err := w.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(wstart); waited > 2*time.Second {
		t.Fatalf("a reader waited %v behind the creator although the holder is still open", waited)
	}
	wg.Wait()
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("the run took %v with the lock held", took)
	}
	if !errors.Is(runErr, partitions.ErrLockTimeout) || slept != 1 {
		t.Fatalf("err = %v, back-offs = %d", runErr, slept)
	}
	if len(res.Created) == 0 || column(t, e, `SELECT coalesce(to_regclass('audit_log_2027_03')::text, '')`)[0] != "" {
		t.Fatalf("the locked table was created or the others were not: %v", res.Created)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if again, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(ctx); err != nil || len(again.Created) != 1 || again.Created[0] != "audit_log_2027_03" {
		t.Fatalf("the next run after the lock is gone: %v %v", again.Created, err)
	}
}

func TestU67ExistingPartitionWithOtherBoundsIsACodedError(t *testing.T) {
	e := setup(t)
	owner, ctx := e.conn(t, "draqen_migrate", "draqen"), context.Background()
	for _, q := range []string{`CREATE TABLE outbox_2026_12_24 PARTITION OF outbox FOR VALUES FROM ('2026-12-24 01:00:00+00') TO ('2026-12-25 01:00:00+00')`,
		`CREATE TABLE change_log_2027_03 (x int)`} {
		if _, err := owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(ctx)
	if !errors.Is(err, partitions.ErrBoundsMismatch) || !strings.Contains(err.Error(), "outbox_2026_12_24") || !strings.Contains(err.Error(), "change_log_2027_03") {
		t.Fatalf("err = %v", err)
	}
	if res.Truncated {
		t.Fatal("a mismatch is not a truncated run")
	}
	if column(t, e, `SELECT count(*)::text FROM partition_registry WHERE partition_name IN ('outbox_2026_12_24', 'change_log_2027_03')`)[0] != "0" {
		t.Fatal("a mismatching partition was registered")
	}
}
