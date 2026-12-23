//go:build dbtest

package fieldcfg_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func lid(s string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(s)) }

const dbSeed = `SELECT set_config('app.workspace_id', ':WA:', false);
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WA:', 'wa', 'A', 'cross_company', '{"v": 1}'), (':WB:', 'wb', 'B', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
SELECT set_config('app.workspace_id', ':WA:', false);
INSERT INTO config_epochs (workspace_id) VALUES (':WA:');
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':TA:', ':WA:', 'ONE', 'One', 'a');
`

const dbSeedB = `SELECT set_config('app.workspace_id', ':WB:', false);
INSERT INTO config_epochs (workspace_id) VALUES (':WB:');
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':TB:', ':WB:', 'ONE', 'One', 'a');
`

type dbRig struct {
	h   db.DB
	tdb *testkit.TestDB
}

func newDBRig(t *testing.T) *dbRig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := strings.NewReplacer(":WA:", lid("wa").String(), ":WB:", lid("wb").String(), ":TA:", lid("ta").String(), ":TB:", lid("tb").String(), ":U:", lid("u").String())
	tdb.OwnerExec(t, r.Replace(dbSeed))
	tdb.OwnerExec(t, r.Replace(dbSeedB))
	return &dbRig{h: h, tdb: tdb}
}

func (r *dbRig) ctx(ws uuid.UUID) context.Context {
	return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: lid("u"), ActorID: lid("u"), MemberType: "internal", ActorType: "system"})
}

func (r *dbRig) rows(t *testing.T, ws uuid.UUID) (n int, epoch int64) {
	t.Helper()
	err := r.h.WithTx(r.ctx(ws), db.TxOptions{ReadOnly: true, Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*), coalesce(max(fields_epoch), 0) FROM effective_field_configs WHERE workspace_id = $1`, ws).Scan(&n, &epoch)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n, epoch
}

func (r *dbRig) bump(t *testing.T, ws uuid.UUID) {
	t.Helper()
	err := r.h.WithTx(r.ctx(ws), db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE config_epochs SET fields_epoch = fields_epoch + 1 WHERE workspace_id = $1`, ws)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCachePgConcurrentColdKeyOneRowAndEpochRefresh(t *testing.T) {
	r := newDBRig(t)
	wa, wb, ta, tb := lid("wa"), lid("wb"), lid("ta"), lid("tb")
	c, err := fieldcfg.NewCache(r.h, fieldcfg.PgCacheStore{}, &fieldcfg.Service{Loader: fieldcfg.PgLoader{}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Effective(r.ctx(wa), wa, ta, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n, ep := r.rows(t, wa); n != 1 || ep != 1 {
		t.Fatalf("rows=%d epoch=%d", n, ep)
	}
	r.bump(t, wa)
	e, err := c.Effective(r.ctx(wa), wa, ta, nil)
	if err != nil || e.Epoch != 2 {
		t.Fatalf("epoch %v err %v", e, err)
	}
	if n, ep := r.rows(t, wa); n != 1 || ep != 2 {
		t.Fatalf("after bump rows=%d epoch=%d", n, ep)
	}
	if n, _ := r.rows(t, wb); n != 0 {
		t.Fatalf("tenant b touched: %d", n)
	}
	// a team of another workspace cannot be folded under this workspace (composite FK and RLS)
	if _, err = c.Effective(r.ctx(wa), wa, tb, nil); err == nil {
		t.Fatal("foreign team must not be cached under another workspace")
	}
	_ = wb
}

func TestRecomputeJobRebuildsEveryCombo(t *testing.T) {
	r := newDBRig(t)
	wa, ta := lid("wa"), lid("ta")
	c, _ := fieldcfg.NewCache(r.h, fieldcfg.PgCacheStore{}, &fieldcfg.Service{Loader: fieldcfg.PgLoader{}})
	j, err := fieldcfg.NewRecomputeJob(fieldcfg.RecomputeJob{DB: r.h, Combos: fieldcfg.PgCombos{}, Cache: c, Store: fieldcfg.PgCacheStore{}})
	if err != nil {
		t.Fatal(err)
	}
	r.bump(t, wa)
	if err = j.Run(r.ctx(wa), jobs.Run{Workspace: wa, Kind: fieldcfg.RecomputeKind}); err != nil {
		t.Fatal(err)
	}
	if n, ep := r.rows(t, wa); n != 1 || ep != 2 {
		t.Fatalf("rows=%d epoch=%d", n, ep)
	}
	if n, _ := r.rows(t, lid("wb")); n != 0 {
		t.Fatal("other workspace rebuilt")
	}
	_ = ta
}
