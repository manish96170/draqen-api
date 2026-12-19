//go:build dbtest

package releases_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/releases"
)

func catalogue(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

// The real Versions service on the real store and the real events unit: every release.* event it stages is accepted by the generated catalogue
// (type, idempotency key, ordering scope, audit row) and lands in the outbox with the sync id the transaction allocated.
func TestServiceOnTheRealStoreAndEventUnit(t *testing.T) {
	r := newRig(t, "n")
	svc := &releases.Versions{Store: r.store, Events: releases.UnitEventsForTest(), Vis: allVisible{r.ws}}
	actor := reqctx.Actor{WorkspaceID: r.ws, UserID: r.member, MemberType: "internal", ActorType: "user", ActorID: r.member}
	ctx := events.WithDeps(reqctx.WithActor(r.ctx, actor), events.Deps{Catalogue: catalogue})
	run := func(fn func(ctx context.Context, tx db.Tx) error) {
		t.Helper()
		if err := r.h.WithTx(ctx, db.TxOptions{}, fn); err != nil {
			t.Fatal(err)
		}
	}
	var v releases.Version
	run(func(ctx context.Context, tx db.Tx) (err error) {
		res, err := svc.Create(ctx, tx, releases.CreateInput{ScopeType: releases.ScopeTeam, TeamID: &r.t1, Name: "v1"})
		v = res.Version
		return err
	})
	for _, to := range []releases.State{releases.StateInProgress, releases.StateReleased, releases.StateArchived} {
		to := to
		run(func(ctx context.Context, tx db.Tx) error {
			_, err := svc.Update(ctx, tx, v.ID, releases.UpdateInput{State: &to})
			return err
		})
	}
	run(func(ctx context.Context, tx db.Tx) error {
		_, err := svc.Update(ctx, tx, v.ID, releases.UpdateInput{Name: ptr("v1-renamed")})
		return err
	})
	run(func(ctx context.Context, tx db.Tx) error { return svc.Delete(ctx, tx, v.ID) })
	types := outboxTypes(t, r)
	want := []string{"release.created", "release.state_changed", "release.state_changed", "release.released", "release.state_changed", "release.updated", "release.deleted"}
	if len(types) != len(want) {
		t.Fatalf("outbox %v, want %v", types, want)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Fatalf("outbox %v, want %v", types, want)
		}
	}
	// workspace and project versions stage the same events (ordering E)
	for _, in := range []releases.CreateInput{{ScopeType: releases.ScopeWorkspace, Name: "w"}, {ScopeType: releases.ScopeProject, ProjectID: &r.p1, Name: "p"}} {
		in := in
		run(func(ctx context.Context, tx db.Tx) error { _, err := svc.Create(ctx, tx, in); return err })
	}
	got := outboxTypes(t, r)
	if len(got) != len(want)+2 || got[len(want)] != "release.created" || got[len(want)+1] != "release.created" {
		t.Fatalf("workspace and project versions: outbox %v", got)
	}
	if n := auditCount(t, r, "release.created"); n != 3 {
		t.Fatalf("release.created audit rows %d, want 3 (team, workspace, project)", n)
	}
	// an unknown id writes nothing
	err := r.h.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		_, err := svc.Update(ctx, tx, uuid.New(), releases.UpdateInput{Name: ptr("x")})
		return err
	})
	if !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
}

// outboxTypes reads the event types of the tenant in sync order as the owner (the app role has no grant on the outbox).
func outboxTypes(t *testing.T, r *rig) []string {
	t.Helper()
	var types []string
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, "SELECT set_config('app.workspace_id', $1, false)", r.ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, "SELECT type FROM outbox WHERE workspace_id = $1 ORDER BY sync_id, seq", r.ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ty string
		if err := rows.Scan(&ty); err != nil {
			t.Fatal(err)
		}
		types = append(types, ty)
	}
	return types
}

func auditCount(t *testing.T, r *rig, action string) int {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, "SELECT set_config('app.workspace_id', $1, false)", r.ws.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := cn.QueryRow(bg, "SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = $2", r.ws, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
