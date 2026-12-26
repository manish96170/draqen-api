//go:build dbtest

package cycles_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const memberSeed = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', ':TAG:-:WS:@example.test', 'U', now()) ON CONFLICT DO NOTHING;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || ':MT:')::uuid, ':WS:', ':KEY:', ':MT:', ':MT:', 'a', false) ON CONFLICT DO NOTHING;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (gen_random_uuid(), ':WS:', ':U:', ':MT:', md5(':WS:' || ':MT:')::uuid, ':ST:', now());
`

// member makes a workspace member (member type and status given) and, when team is not Nil, a member of that team.
func (r *rig) member(t *testing.T, tag, memberType, status string, team uuid.UUID) uuid.UUID {
	t.Helper()
	u := id("u" + tag + r.tag)
	r.tdb.OwnerExec(t, strings.NewReplacer(":WS:", r.ws.String(), ":U:", u.String(), ":TAG:", tag, ":MT:", memberType, ":KEY:", map[string]string{"internal": "developer", "customer": "customer_user"}[memberType], ":ST:", status).Replace(memberSeed))
	if team != uuid.Nil {
		r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ('%s', '%s', '%s')`, r.ws, r.ws, team, u))
	}
	return u
}

// capRig is a rig with a real capacity service over the real stores.
type capRig struct {
	*rig
	svc  *cycles.Cycles
	ev   *rec
	gate *ownGate
	set  *capSetting
}

func newCapRig(t *testing.T, tag string) *capRig {
	t.Helper()
	r := newRig(t, tag)
	ev := &rec{}
	g := &ownGate{Authorizer: &testkit.Authorizer{}}
	set := &capSetting{}
	svc, err := cycles.New(r.h, r.store, ev, g, allVisible{r.ws}, &policy{})
	if err != nil {
		t.Fatal(err)
	}
	svc.WithCapacity(cycles.PgCapacity{}, set)
	return &capRig{rig: r, svc: svc, ev: ev, gate: g, set: set}
}

func (r *capRig) ctxOf(u uuid.UUID) context.Context {
	return reqctx.WithActor(r.ctx, reqctx.Actor{WorkspaceID: r.ws, UserID: u, MemberType: "internal", ActorType: "user"})
}

func (r *capRig) sysCtx() context.Context {
	return reqctx.WithActor(r.ctx, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal", ActorType: "system"})
}

func (r *capRig) put(ctx context.Context, cycle uuid.UUID, rows ...cycles.CapacityInput) (res cycles.CapacityResult, err error) {
	err = r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		res, err = r.svc.PutCapacity(ctx, tx, cycle, rows)
		return err
	})
	return res, err
}

func (r *capRig) status(t *testing.T, ctx context.Context, cycle uuid.UUID) cycles.CapacityList {
	t.Helper()
	var l cycles.CapacityList
	err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) (err error) {
		l, err = r.svc.CapacityStatus(ctx, tx, cycle)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

type dbRow struct {
	Capacity float64
	Avail    int
	Off      float64
	Auto     bool
	SetBy    *uuid.UUID
}

// rows reads member_capacity of a cycle through the owner connection (RLS does not hide a row from the check).
func (r *rig) capRows(t *testing.T, cycle uuid.UUID) map[uuid.UUID]dbRow {
	t.Helper()
	c := r.tdb.OwnerConn(t)
	defer c.Close(bg)
	if _, err := c.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := c.Query(bg, `SELECT user_id, capacity::float8, availability_pct, time_off_days::float8, auto_copied, set_by_id FROM member_capacity WHERE cycle_id = $1`, cycle)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[uuid.UUID]dbRow{}
	for rows.Next() {
		var u uuid.UUID
		var d dbRow
		if err := rows.Scan(&u, &d.Capacity, &d.Avail, &d.Off, &d.Auto, &d.SetBy); err != nil {
			t.Fatal(err)
		}
		out[u] = d
	}
	return out
}

func (r *rig) total(t *testing.T, cycle uuid.UUID) float64 {
	t.Helper()
	c := r.tdb.OwnerConn(t)
	defer c.Close(bg)
	if _, err := c.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	var v float64
	if err := c.QueryRow(bg, `SELECT capacity_total::float8 FROM cycles WHERE id = $1`, cycle).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}
