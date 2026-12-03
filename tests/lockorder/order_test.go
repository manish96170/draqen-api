//go:build dbtest

package lockorder

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// res is one lockable row; from is the "table WHERE ..." tail of a SELECT 1 ... FOR UPDATE.
type res struct{ name, from string }

// workspace_sync is locked through lo_probe_sync: draqen_app holds only SELECT on it (U58), and FOR UPDATE needs UPDATE.
func (r res) sql(suffix string) string {
	if r.name == "workspace_sync" {
		return "SELECT 1 FROM lo_probe_sync(" + strconv.FormatBool(suffix != "") + ")"
	}
	return "SELECT 1 FROM " + r.from + " FOR UPDATE" + suffix
}

var (
	rStatus = res{"status 1", "lo_statuses WHERE id = 1"}
	rSync   = res{"workspace_sync", "workspace_sync WHERE workspace_id = current_setting('app.workspace_id')::uuid"}
	rDraft  = res{"config draft", "lo_config_drafts WHERE id = 1"}
	rConfig = res{"config epoch", "lo_config_epochs"}
	rRoles  = res{"roles epoch", "authz_epochs WHERE subject_id = '00000000-0000-0000-0000-000000000000'::uuid"}
	rSubj   = res{"subject epoch 1", "authz_epochs WHERE subject_id = '00000000-0000-0000-0000-000000000001'::uuid"}
)

func rTeam(id int) res {
	return res{"team counter", "lo_team_counters WHERE team_id = " + strconv.Itoa(id)}
}
func rIssue(id int) res { return res{"issue", "lo_issues WHERE id = " + strconv.Itoa(id)} }

// expectedLocks is the spec order (data-model/02 3.1, DEC-2) written out independently of the executed statements: for the probe
// parameters (n = 0: teams 1 and 2, issue 1, bulk issues 1, 5, 8) the rows each shape must hold, in the order it must take them.
// Teams ascend by team_id, issues ascend by id, config draft precedes config epoch, roles epoch precedes subject epochs, and
// workspace_sync is last. Statements that lock nothing probe-able (audit.write, inserts of new rows) are absent.
var expectedLocks = map[string][]res{
	"create":        {rStatus, rTeam(1), rSync},
	"move":          {rStatus, rTeam(1), rTeam(2), rIssue(1), rSync},
	"bulk-status":   {rStatus, rIssue(1), rIssue(5), rIssue(8), rSync},
	"comment":       {rIssue(1), rSync},
	"access-change": {rRoles, rSubj, rSync},
	"publish":       {rDraft, rConfig, rSync},
}

func oracleParams() params { return params{uid: uids.Add(1), n: 0} }

// scheduleCase: a blocker holds want[m]; the shape is run until it is blocked behind the blocker, and then the rows it holds are
// exactly want[:m] (the earlier resources, in order) and none of want[m+1:]. Over every m this proves the full order of the shape.
func scheduleCase(ctx context.Context, t *testing.T, pool *pgxpool.Pool, sh shape, want []res, m int, ws string) {
	t.Helper()
	blocker, bpid, err := beginIn(ctx, pool, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = blocker.Exec(ctx, want[m].sql("")); err != nil {
		t.Fatalf("%s: blocker could not lock %s: %v", sh.name, want[m].name, err)
	}
	tx, spid, err := beginIn(ctx, pool, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	p := oracleParams()
	done := make(chan error, 1)
	go func() {
		for _, s := range sh.steps {
			if err := s.run(ctx, tx, p); err != nil {
				done <- err
				return
			}
		}
		done <- tx.Commit(ctx)
	}()
	if err = blockedBy(ctx, pool, spid, bpid); err != nil {
		t.Fatalf("%s: never blocked behind the holder of %s (%d): %v", sh.name, want[m].name, m, err)
	}
	for j, r := range want {
		if j == m {
			continue
		}
		held, perr := probe(ctx, pool, ws, r)
		if perr != nil {
			t.Fatal(perr)
		}
		if wantHeld := j < m; held != wantHeld {
			t.Errorf("%s blocked at %s (position %d): %s (position %d) held=%v, the spec order requires %v", sh.name, want[m].name, m, r.name, j, held, wantHeld)
		}
	}
	if err = blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Errorf("%s: after the holder released, the shape failed: %v", sh.name, err)
	}
}

// checkLockOrder asserts the lock order of every shape resource by resource, against hard-coded spec orders (independent of the labels).
func checkLockOrder(t *testing.T, d *testkit.TestDB) {
	p := oracleParams()
	if l, h := p.teams(); l != 1 || h != 2 || issue(p)[0] != int64(1) || !slices.Equal(ids(p)[0].([]int64), []int64{1, 5, 8}) {
		t.Fatal("oracle parameters changed: the expected resources no longer describe the executed rows")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for i, sh := range shapes {
		ws := pairWorkspace(100+i, 0)
		seed(ctx, t, d.Pool(), ws)
		prime, err := d.Pool().Begin(ctx) // creates the workspace_sync row, so it can be locked by the holder
		if err != nil {
			t.Fatal(err)
		}
		if _, err = prime.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true), ops.next_sync_id(1)", ws); err == nil {
			err = prime.Commit(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		want, ok := expectedLocks[sh.name]
		if !ok {
			t.Fatalf("shape %s has no expected lock order", sh.name)
		}
		for m := range want {
			scheduleCase(ctx, t, d.Pool(), sh, want, m, ws)
		}
	}
	if len(expectedLocks) != len(shapes) {
		t.Fatalf("%d expected orders for %d shapes", len(expectedLocks), len(shapes))
	}
}
