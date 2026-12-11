//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// u67RefusedWhole puts one row in the DEFAULT partition of parent at at, runs the creator and asserts nothing was created or registered for the table.
func u67RefusedWhole(t *testing.T, parent, period string, at time.Time) {
	t.Helper()
	e := setup(t)
	u67BootTable(t, e, parent, period)
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `INSERT INTO `+parent+` (id, created_at) VALUES (gen_random_uuid(), $1)`, at); err != nil {
		t.Fatal(err)
	}
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(context.Background())
	if !errors.Is(err, partitions.ErrDefaultHasRows) {
		t.Fatalf("err = %v, want partition_default_has_rows", err)
	}
	if got := u67Made(res, parent+"_"); len(got) != 0 {
		t.Fatalf("created %v although the DEFAULT partition holds a row of a later span", got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_inherits WHERE inhparent = to_regclass($1)`, "public."+parent); got[0] != "1" {
		t.Fatalf("partitions of %s = %v, want only the DEFAULT", parent, got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE parent_table = $1 AND range_to < 'infinity'`, parent); got[0] != "0" {
		t.Fatalf("registry rows = %v after a refused create", got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM `+parent+`_default`); got[0] != "1" {
		t.Fatalf("rows in DEFAULT = %v, want the row kept", got)
	}
}

func TestU67DefaultRowInALaterMonthlySpanCreatesNothing(t *testing.T) {
	u67RefusedWhole(t, "zz_boot", "month", time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC))
}

func TestU67DefaultRowInALaterDailySpanCreatesNothing(t *testing.T) {
	u67RefusedWhole(t, "zz_day", "day", u67Now.AddDate(0, 0, 20))
}
