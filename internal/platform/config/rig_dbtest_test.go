//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA   = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB   = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	admin = uuid.MustParse("00000002-0000-4000-8000-000000000002")
	t0    = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	bg    = context.Background()
	subj  = config.Subject{Domain: "workflow", ID: uuid.MustParse("00000003-0000-4000-8000-000000000003")}
)

func catalogue(typ string) (events.CatEvent, bool) {
	switch typ {
	case "config_version.published", "config_version.restored":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "V", Ordering: "W", Audit: true}, true
	case "config_draft.discarded": // catalogue 3.22: idempotency N, audit only
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "N", Ordering: "W", Audit: true}, true
	}
	return events.CatEvent{}, false
}

// denyEnt is a plan without draft_publish.
type denyEnt struct{ entitlements.Service }

func (denyEnt) Check(context.Context, uuid.UUID, string) error {
	return apperr.EntitlementRequired("draft_publish")
}

// allowEnt is a plan with every feature.
type allowEnt struct{ entitlements.Service }

func (allowEnt) Check(context.Context, uuid.UUID, string) error { return nil }

type rig struct {
	d   *testkit.TestDB
	dbh db.DB
	eng *config.Service
	dom *fakeDomain
	clk *clock.FakeClock
}

func newRig(t *testing.T, ent entitlements.Service) *rig { return newRigWith(t, ent, false) }

func newRigWith(t *testing.T, ent entitlements.Service, async bool) *rig {
	t.Helper()
	if ent == nil {
		ent = allowEnt{}
	}
	d := testkit.NewDB(t)
	// workspaces is a global table with no insert policy: the owner seeds it with FORCE lifted for the statement (config_epochs references it).
	d.OwnerExec(t, `ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY; INSERT INTO workspaces (id, slug, name) VALUES ('`+wsA.String()+`', 'ws-a', 'A'), ('`+wsB.String()+`', 'ws-b', 'B'); ALTER TABLE workspaces FORCE ROW LEVEL SECURITY`)
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	r := &rig{d: d, dbh: dbh, dom: &fakeDomain{name: "workflow", ent: "draft_publish", live: json.RawMessage(`{}`)}, clk: clock.Fake(t0)}
	if r.eng, err = config.New(config.Deps{Domains: []config.Domain{r.dom}, Entitlements: ent, AsyncValidation: async}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) ctx(ws uuid.UUID) context.Context {
	c := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: admin, MemberType: "internal", ActorType: "user"})
	return events.WithDeps(clock.WithContext(c, r.clk), events.Deps{Catalogue: catalogue})
}

func (r *rig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	return r.dbh.WithTx(r.ctx(ws), db.TxOptions{}, fn)
}

// must runs fn in a committed transaction of wsA.
func (r *rig) must(t *testing.T, fn func(ctx context.Context, tx db.Tx) error) {
	t.Helper()
	if err := r.tx(wsA, fn); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) scalar(t *testing.T, ws uuid.UUID, sql string, args ...any) (out string) {
	t.Helper()
	err := r.dbh.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, sql, args...).Scan(&out)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (r *rig) outboxOf(t *testing.T, ws uuid.UUID, typ string) (out []map[string]any) {
	t.Helper()
	r.d.OwnerExec(t, `GRANT SELECT ON outbox TO draqen_app`)
	err := r.dbh.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error {
		rows, err := q.Query(ctx, `SELECT envelope FROM outbox WHERE workspace_id = $1 AND type = $2 ORDER BY seq, created_at`, ws, typ)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var m map[string]any
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
