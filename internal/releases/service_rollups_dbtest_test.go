//go:build dbtest

package releases_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
	"github.com/manish96170/draqen-api/internal/releases"
)

// fullVisible admits every live issue: the stored counters must equal the live count of a viewer who sees all of them.
type fullVisible struct{ ws uuid.UUID }

func (a fullVisible) Compose(context.Context, db.Querier, visibility.Request) (visibility.Composed, error) {
	return visibility.TestOnlyWorkspace(a.ws, "i"), nil
}

func (r *rig) owner(t *testing.T, sql string, args ...any) {
	t.Helper()
	r.tdb.OwnerExec(t, fmt.Sprintf("SELECT set_config('app.workspace_id', '%s', false);\n", r.ws)+fmt.Sprintf(sql, args...))
}

func (r *rig) deliver(t *testing.T, c *releases.RollupConsumer, typ string, issue uuid.UUID, evID string, from map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"issue": map[string]any{"id": issue}})
	e := events.Envelope{ID: id(evID), Type: typ, WorkspaceID: r.ws, Payload: raw, Entity: events.EntityRef{Type: "issue", ID: issue}}
	if from != nil {
		e.Meta.UpdatedFrom, _ = json.Marshal(from)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error { return c.Handle(ctx, e) })
}

func (r *rig) stored(t *testing.T, v uuid.UUID) releases.Counters {
	t.Helper()
	var got releases.Version
	r.tx(t, func(ctx context.Context, tx db.Tx) (err error) { got, err = r.store.Get(ctx, tx, r.ws, v); return })
	return got.Counters
}

func (r *rig) live(t *testing.T, v uuid.UUID) releases.Counters {
	t.Helper()
	var c releases.Counters
	r.tx(t, func(ctx context.Context, tx db.Tx) (err error) {
		c, err = r.store.LiveCounts(ctx, tx, fullVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal"}, v)
		return
	})
	return c
}

func (r *rig) wantEqualLive(t *testing.T, step string, v uuid.UUID, restricted int) {
	t.Helper()
	want := r.live(t, v)
	want.Restricted = restricted
	if got := r.stored(t, v); got != want {
		t.Errorf("%s: stored %+v, live %+v", step, got, want)
	}
}

func TestRollupEqualsLiveCountsAfterEventsRedeliveryAndOutOfOrder(t *testing.T) {
	r := newRig(t, "ru")
	c := &releases.RollupConsumer{Store: releases.PgRollups{}}
	v1 := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil)
	v2 := r.add(t, "v2", releases.ScopeTeam, &r.t1, nil)
	a := r.issue(t, "a", r.t1, nil, "started", "k1")
	b := r.issue(t, "b", r.t1, nil, "completed", "k2")
	s := r.restricted(t, "s", r.t1, "canceled", "k3")
	for _, is := range []uuid.UUID{a, b, s} {
		r.link(t, is, v1.ID, "fix")
	}
	r.link(t, a, v2.ID, "affects") // an affects link never counts
	r.deliver(t, c, "issue.created", a, "e1", nil)
	r.wantEqualLive(t, "created", v1.ID, 0)
	// KNOWN GAP (docs): the jobs run as the app role and issues.security_level_guard hides a restricted issue from it, so neither the stored counters nor
	// restricted_count see it until the platform offers an elevated read (the same limit as the customers counters). The test records that value.
	if got := r.stored(t, v1.ID); got != (releases.Counters{Issues: 2, Fixed: 1, Done: 1, Unresolved: 1}) {
		t.Fatalf("%+v", got)
	}
	if got := r.stored(t, v2.ID); got != (releases.Counters{}) {
		t.Fatalf("affects must not count: %+v", got)
	}
	// the fix version changes from v1 to v2 (the event names the old one): both are recomputed
	r.owner(t, "DELETE FROM issue_versions WHERE issue_id = '%s' AND version_id = '%s'; INSERT INTO issue_versions (workspace_id, issue_id, version_id, kind) VALUES ('%s','%s','%s','fix')", a, v1.ID, r.ws, a, v2.ID)
	r.deliver(t, c, "issue.updated", a, "e2", map[string]any{"fix_version_ids": []uuid.UUID{v1.ID}})
	r.wantEqualLive(t, "moved", v1.ID, 0)
	r.wantEqualLive(t, "moved", v2.ID, 0)
	// redelivery and an older event delivered late recompute from live data: no change, no regression
	r.deliver(t, c, "issue.updated", a, "e2", map[string]any{"fix_version_ids": []uuid.UUID{v1.ID}})
	r.deliver(t, c, "issue.created", a, "e1", nil)
	r.wantEqualLive(t, "redelivered", v1.ID, 0)
	r.wantEqualLive(t, "redelivered", v2.ID, 0)
	// status change and soft delete
	r.owner(t, "UPDATE issues SET status_category = 'completed', status_id = '%s' WHERE id = '%s'", r.statusOf("completed"), a)
	r.deliver(t, c, "issue.status_changed", a, "e3", nil)
	r.wantEqualLive(t, "status", v2.ID, 0)
	r.owner(t, "UPDATE issues SET deleted_at = now() WHERE id = '%s'", b)
	r.deliver(t, c, "issue.deleted", b, "e4", nil)
	r.wantEqualLive(t, "deleted", v1.ID, 0)
	// the restriction is lifted and set again
	r.owner(t, "ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = NULL WHERE id = '%s'; ALTER TABLE issues ENABLE TRIGGER issues_security_guard", s)
	r.deliver(t, c, "issue.security_level_changed", s, "e5", nil)
	r.wantEqualLive(t, "unrestricted", v1.ID, 0)
	if got := r.stored(t, v1.ID); got != (releases.Counters{Issues: 1, Unresolved: 1}) { // the formerly restricted issue is now counted (the rig gives it a backlog status)
		t.Fatalf("%+v", got)
	}
}

func TestRollupIgnoresForeignWorkspaceVersionsAndIssues(t *testing.T) {
	r, o := newRig(t, "ra"), newRig(t, "rb")
	vo := o.add(t, "vo", releases.ScopeTeam, &o.t1, nil)
	io := o.issue(t, "io", o.t1, nil, "started", "k1")
	o.link(t, io, vo.ID, "fix")
	before := o.stored(t, vo.ID)
	c := &releases.RollupConsumer{Store: releases.PgRollups{}}
	r.deliver(t, c, "issue.updated", io, "x1", map[string]any{"fix_version_ids": []uuid.UUID{vo.ID}}) // ids of another workspace in a payload of this one
	if got := o.stored(t, vo.ID); got != before {
		t.Fatalf("foreign version was touched: %+v", got)
	}
	if before != (releases.Counters{}) || o.live(t, vo.ID).Issues != 1 {
		t.Fatalf("setup: the foreign counters must be stale: %+v", before)
	}
}

func TestConcurrentRecomputesConvergeOnTheLiveCount(t *testing.T) {
	r := newRig(t, "rc")
	v := r.add(t, "v", releases.ScopeTeam, &r.t1, nil)
	for i := 0; i < 6; i++ {
		r.link(t, r.issue(t, fmt.Sprint("i", i), r.t1, nil, "started", fmt.Sprint("k", i)), v.ID, "fix")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := releases.RecomputeVersion(r.ctx, r.h, releases.PgRollups{}, r.ws, v.ID); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	r.wantEqualLive(t, "concurrent", v.ID, 0)
	if ch, err := releases.RecomputeVersion(r.ctx, r.h, releases.PgRollups{}, r.ws, v.ID); err != nil || ch {
		t.Fatalf("a repeat must change nothing: %v %v", ch, err)
	}
	if ch, err := releases.RecomputeVersion(r.ctx, r.h, releases.PgRollups{}, r.ws, id("missing")); err != nil || ch {
		t.Fatalf("a missing version is quiet: %v %v", ch, err)
	}
}

func TestReconcileRepairsDriftAcrossPagesAndOnlyOwnWorkspace(t *testing.T) {
	r := newRig(t, "rr")
	var vs []uuid.UUID
	for i := 0; i < releases.ReconcileBatch+5; i++ {
		v := r.add(t, fmt.Sprint("v", i), releases.ScopeTeam, &r.t1, nil)
		vs = append(vs, v.ID)
	}
	r.link(t, r.issue(t, "x", r.t1, nil, "completed", "k1"), vs[0], "fix")
	r.link(t, r.restricted(t, "y", r.t1, "started", "k2"), vs[len(vs)-1], "fix")
	n, err := releases.ReconcileVersions(r.ctx, r.h, releases.PgRollups{}, r.ws)
	if err != nil || n != 1 { // the restricted link is invisible to the app role (known gap)
		t.Fatalf("%d %v", n, err)
	}
	r.wantEqualLive(t, "first", vs[0], 0)
	r.wantEqualLive(t, "last", vs[len(vs)-1], 0)
	if n, err = releases.ReconcileVersions(r.ctx, r.h, releases.PgRollups{}, r.ws); err != nil || n != 0 {
		t.Fatalf("second run must repair nothing: %d %v", n, err)
	}
}

func TestRollupJobPayloadCapAndWorkspaceFromRow(t *testing.T) {
	r := newRig(t, "rj")
	v := r.add(t, "v", releases.ScopeTeam, &r.t1, nil)
	r.link(t, r.issue(t, "x", r.t1, nil, "started", "k1"), v.ID, "fix")
	j := releases.RollupJob{DB: r.h, Store: releases.PgRollups{}}
	p, _ := json.Marshal(releases.RollupPayload{Versions: []uuid.UUID{v.ID}})
	if err := j.Run(bg, jobsRun(r.ws, p)); err != nil {
		t.Fatal(err)
	}
	r.wantEqualLive(t, "job", v.ID, 0)
	if err := j.Run(bg, jobsRun(uuid.Nil, p)); err == nil {
		t.Fatal("a job without a workspace must be refused")
	}
}

func jobsRun(ws uuid.UUID, payload []byte) jobs.Run {
	return jobs.Run{Workspace: ws, Kind: releases.RollupKind, Payload: payload}
}
