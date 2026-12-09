//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// u67Up is the deploy: migrate.Up on the owner connection with the real tree at the fake time now.
func u67Up(e *env, now time.Time) ([]migrate.Record, error) {
	return migrate.Up(context.Background(), migrate.UpParams{DSN: e.dsn("draqen_migrate", "draqen"), Dir: root + "/db/migrations", Release: "0.0.1", Clock: clock.Fake(now)})
}

// u67Cover reads the coverage as the system role (the identity of tick-partitions), keyed by parent.
func u67Cover(t *testing.T, e *env, now time.Time) map[string]partitions.Cover {
	t.Helper()
	all, err := partitions.Coverage(context.Background(), e.conn(t, "draqen_system", "draqen"), clock.Fake(now))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]partitions.Cover{}
	for _, c := range all {
		out[c.Parent] = c
	}
	return out
}

func u67Low(t *testing.T, e *env, now time.Time) []string {
	t.Helper()
	var low []string
	_, err := partitions.ReportCoverage(context.Background(), e.conn(t, "draqen_system", "draqen"), clock.Fake(now), func(_ context.Context, c partitions.Cover) error {
		low = append(low, c.Parent)
		return nil
	})
	if (err == nil) != (len(low) == 0) {
		t.Fatalf("low = %v but err = %v", low, err)
	}
	return low
}
