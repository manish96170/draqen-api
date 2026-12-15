//go:build dbtest

package cycles_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var testKey = []byte("0123456789abcdef0123456789abcdef")

var bg = context.Background()

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

var t0 = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) // a Monday

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':T:', ':WS:', 'CYC', 'Cycles', 'a'), (':T2:', ':WS:', 'CYD', 'Other', 'b');
`

type rig struct {
	h        db.DB
	tdb      *testkit.TestDB
	ws, team uuid.UUID
	team2    uuid.UUID
	store    cycles.PgStore
	clk      *clock.FakeClock
	ctx      context.Context
	tag      string
}

func newRig(t *testing.T, tag string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: id(tag + "ws"), team: id(tag + "t"), team2: id(tag + "t2"), clk: clock.Fake(t0.Add(30 * 24 * time.Hour)), tag: tag}
	r.store = cycles.PgStore{CursorKey: testKey}
	r.ctx = clock.WithContext(bg, r.clk)
	tdb.OwnerExec(t, strings.NewReplacer(":WS:", r.ws.String(), ":T:", r.team.String(), ":T2:", r.team2.String()).Replace(seedTmpl))
	return r
}

func (r *rig) tx(t *testing.T, fn func(ctx context.Context, q db.Querier) error) {
	t.Helper()
	if err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

// day returns t0 plus n days.
func day(n int) time.Time { return t0.AddDate(0, 0, n) }

func (r *rig) insert(t *testing.T, team uuid.UUID, number, startDay, lenDays, coolDays int) cycles.Cycle {
	t.Helper()
	var c cycles.Cycle
	r.tx(t, func(ctx context.Context, q db.Querier) (err error) {
		c, err = r.store.Insert(ctx, q, cycles.NewCycle{ID: id("c" + team.String() + string(rune('a'+number))), WorkspaceID: r.ws, TeamID: team, Number: number,
			StartsAt: day(startDay), EndsAt: day(startDay + lenDays), CooldownEndsAt: day(startDay + lenDays + coolDays)})
		return
	})
	return c
}
