//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// F00-U119 (B52-6): the system role reads the instance defaults of feature_flags_effective and nothing else about flags.
func TestSystemRoleReadsOnlyTheInstanceDefaultsThroughTheView(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, sys := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_system", "draqen")
	for _, s := range []string{
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'only_b', '` + wsB.String() + `', true)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'dflt', NULL, false)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'dflt', '` + wsA.String() + `', true)`,
	} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := sys.Query(ctx, `SELECT key, is_enabled, instance_default FROM feature_flags_effective ORDER BY key`)
	if err != nil {
		t.Fatalf("the system role must read the view: %v", err)
	}
	var keys []string
	for rows.Next() {
		var k string
		var on, inst bool
		if err := rows.Scan(&k, &on, &inst); err != nil {
			t.Fatal(err)
		}
		if on || !inst {
			t.Errorf("%s: the system role must see the instance default (off), saw enabled=%v instance=%v", k, on, inst)
		}
		keys = append(keys, k)
	}
	rows.Close()
	if len(keys) != 1 || keys[0] != "dflt" {
		t.Fatalf("a tenant flag is visible to the system role: %v", keys)
	}
	for _, s := range []string{
		`SELECT * FROM feature_flags`, `INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'x', NULL, true)`,
		`UPDATE feature_flags_effective SET is_enabled = true`, `DELETE FROM feature_flags_effective`, `SELECT * FROM instance_config_public`,
	} {
		if _, err := sys.Exec(ctx, s); sqlState(err) != "42501" && sqlState(err) != "55000" { // no privilege, or a view that cannot be written at all
			t.Errorf("%s: want a refusal, got %v", s, err)
		}
	}
}

func TestPgSourceServesTheNilWorkspaceOnTheSystemPoolWithoutAnActor(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, s := range []string{
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled, rollout_percent) VALUES (gen_random_uuid(), 'dflt', NULL, true, 40)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'dflt', '` + wsA.String() + `', false)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'only_b', '` + wsB.String() + `', true)`,
	} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	d, err := db.Open(ctx, db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.dsn("draqen_app", "draqen"), SystemDSN: e.dsn("draqen_system", "draqen"),
		PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	sysSrc, err := flags.NewPgSource(d, flags.WithSystemInstance())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sysSrc.Load(ctx, uuid.Nil)
	if err != nil || len(rows) != 1 || rows[0].Key != "dflt" || !rows[0].Enabled || rows[0].Rollout != 40 || rows[0].Workspace != uuid.Nil {
		t.Fatalf("no actor, nil workspace: %v %+v", err, rows)
	}
	plain, _ := flags.NewPgSource(d)
	if _, err := plain.Load(ctx, uuid.Nil); !errors.Is(err, db.ErrNoActor) {
		t.Fatalf("without the option the nil workspace still needs an actor: %v", err)
	}
	rows, err = sysSrc.Load(ctx, wsA)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rows {
		if f.Key == "dflt" && (f.Enabled || f.Workspace != wsA) {
			t.Fatalf("a workspace load stays on the app role and sees the override: %+v", f)
		}
	}
	wsCtx := reqctx.WithActor(ctx, reqctx.Actor{WorkspaceID: wsA, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	if _, err := sysSrc.Load(wsCtx, uuid.Nil); !errors.Is(err, flags.ErrWorkspaceActor) {
		t.Fatalf("a workspace actor must not read the defaults: %v", err)
	}
}
