//go:build dbtest

package roles

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
	"github.com/manish96170/draqen-api/internal/platform/partitions/gate"
)

// u67LowNow is the first day the bootstrap partitions (the last ends 2026-12-24 00:00) leave a daily table under the 14-day threshold.
var u67LowNow = u67Now.AddDate(0, 0, 1)

func TestU67MigrateUpExtendsCoverageToTheHorizonAndIsIdempotent(t *testing.T) {
	e := setup(t)
	if c := u67Cover(t, e, u67Now); c["outbox"].Days != 14 || c["consumer_inbox"].Days != 14 || len(u67Low(t, e, u67Now)) != 0 {
		t.Fatalf("the bootstrap partitions give 14 days at %v: %+v", u67Now, c)
	}
	if c := u67Cover(t, e, u67LowNow); c["outbox"].Days != 13 || c["consumer_inbox"].Days != 13 {
		t.Fatalf("one day later: %+v", c)
	}
	if low := u67Low(t, e, u67LowNow); !slices.Contains(low, "outbox") || !slices.Contains(low, "consumer_inbox") {
		t.Fatalf("low = %v", low)
	}
	if _, err := u67Up(e, u67Now); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	c := u67Cover(t, e, u67Now)
	if c["outbox"].Days != 30 || c["consumer_inbox"].Days != 30 || !c["outbox"].Until.Equal(time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)) || c["change_log"].Days < 60 {
		t.Fatalf("coverage after the deploy: %+v", c)
	}
	if low := u67Low(t, e, u67Now); len(low) != 0 {
		t.Fatalf("still low after the deploy: %v", low)
	}
	again, err := migrate.Partitions(context.Background(), migrate.PartitionParams{DSN: e.dsn("draqen_migrate", "draqen"), Clock: clock.Fake(u67Now), AutoDrop: "off"})
	if err != nil || len(again.Created) != 0 || again.Existing == 0 {
		t.Fatalf("the second run must be a no-op: %+v %v", again, err)
	}
}

func TestU67PartitionStepRunsAsTheOwnerAndRuntimeRolesStillCannotCreate(t *testing.T) {
	e := setup(t)
	if _, err := u67Up(e, u67Now); err != nil {
		t.Fatal(err)
	}
	if got := column(t, e, `SELECT relowner::regrole::text FROM pg_class WHERE relname = 'outbox_2027_01_08'`); len(got) != 1 || got[0] != "draqen_migrate" {
		t.Fatalf("the new partition is owned by %v", got)
	}
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		_, err := e.conn(t, role, "draqen").Exec(context.Background(), `CREATE TABLE outbox_2027_01_09 PARTITION OF outbox FOR VALUES FROM ('2027-01-09 00:00:00+00') TO ('2027-01-10 00:00:00+00')`)
		if err == nil || !strings.Contains(err.Error(), "42501") {
			t.Errorf("%s created a partition: %v", role, err)
		}
	}
	if got := column(t, e, `SELECT coalesce(to_regclass('outbox_2027_01_09')::text, '')`); got[0] != "" {
		t.Fatal("a runtime role created a partition")
	}
}

func TestU67MigrateUpFailsClosedWhenTheCreatorFails(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `CREATE TABLE outbox_2026_12_24 PARTITION OF outbox FOR VALUES FROM ('2026-12-24 01:00:00+00') TO ('2026-12-25 01:00:00+00')`); err != nil {
		t.Fatal(err)
	}
	_, err := u67Up(e, u67Now)
	if !errors.Is(err, migrate.ErrPartitions) || !errors.Is(err, partitions.ErrBoundsMismatch) {
		t.Fatalf("the migrate run must fail with the coded error: %v", err)
	}
	if got := migrate.Reason(err); !strings.Contains(got, "partition_step_failed") || !strings.Contains(got, "partition_bounds_mismatch") {
		t.Fatalf("reason: %s", got)
	}
}

// The scenario of the deadline: the bootstrap partitions end 2026-12-23. The deploy of 12-22 extends past it, and a row of 12-24 lands in a real partition.
func TestU67DeployOn1222KeepsTheRowsOf1224OutOfTheDefaultPartition(t *testing.T) {
	e := setup(t)
	today := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	if c := u67Cover(t, e, today); c["outbox"].Days != 1 || len(u67Low(t, e, today)) < 2 {
		t.Fatalf("one day before the end the coverage is %+v", c["outbox"])
	}
	if _, err := u67Up(e, today); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if err := u67Insert(e, t, at); err != nil {
		t.Fatal(err)
	}
	if got := u67Home(t, e, at); got != "outbox_2026_12_24" {
		t.Fatalf("the row of 12-24 is in %s", got)
	}
	su := e.conn(t, "postgres", "draqen")
	var inbox string
	if _, err := su.Exec(context.Background(), `INSERT INTO consumer_inbox (consumer, event_id, workspace_id, processed_at) VALUES ('c', gen_random_uuid(), gen_random_uuid(), '2026-12-24 12:00+00')`); err != nil {
		t.Fatal(err)
	}
	if err := su.QueryRow(context.Background(), `SELECT tableoid::regclass::text FROM consumer_inbox WHERE processed_at = '2026-12-24 12:00+00'`).Scan(&inbox); err != nil || inbox != "consumer_inbox_2026_12_24" {
		t.Fatalf("consumer_inbox row in %q: %v", inbox, err)
	}
	for _, p := range []string{"outbox", "consumer_inbox"} {
		if rows, state := u67Gate(t, e, p); rows != 0 || state != "open" {
			t.Errorf("%s gate: %d %s", p, rows, state)
		}
	}
	if c := u67Cover(t, e, today); c["outbox"].Days != 30 || len(u67Low(t, e, today)) != 0 {
		t.Fatalf("coverage after the deploy: %+v", c["outbox"])
	}
}

func TestU67GateTickAlertsOnLowCoverageAndClearsAfterTheDeploy(t *testing.T) {
	e := setup(t)
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.dsn("draqen_app", "draqen"), SystemDSN: e.dsn("draqen_system", "draqen"),
		PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	var low []string
	tick := gate.GateTick(d, clock.Fake(u67LowNow), gate.Alerts{Coverage: func(_ context.Context, c partitions.Cover) error { low = append(low, c.Parent); return nil }})
	if err := tick(context.Background()); !errors.Is(err, partitions.ErrLowCoverage) || !slices.Contains(low, "outbox") || !slices.Contains(low, "consumer_inbox") {
		t.Fatalf("tick = %v, alerts = %v", err, low)
	}
	if _, err := u67Up(e, u67LowNow); err != nil {
		t.Fatal(err)
	}
	low = nil
	if err := tick(context.Background()); err != nil || len(low) != 0 {
		t.Fatalf("after the deploy: %v %v", err, low)
	}
}
