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
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/releases"
)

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
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	r.wantEqualLive(t, "first", vs[0], 0)
	r.wantEqualLive(t, "last", vs[len(vs)-1], 1)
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

// The review scenario: one ordinary started issue and one restricted completed issue. The rollup (app role) cannot read the restricted one, yet the stored
// restricted_count is above 0, so an internal viewer is served live counts and never the undercount.
func TestRollupNeverLetsAnInternalViewerReadAnUndercount(t *testing.T) {
	r := newRig(t, "rv")
	v := r.add(t, "v", releases.ScopeTeam, &r.t1, nil)
	r.link(t, r.issue(t, "o", r.t1, nil, "started", "k1"), v.ID, "fix")
	r.link(t, r.restricted(t, "s", r.t1, "completed", "k2"), v.ID, "fix")
	if _, err := releases.RecomputeVersion(r.ctx, r.h, releases.PgRollups{}, r.ws, v.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.stored(t, v.ID); got.Restricted < 1 {
		t.Fatalf("restricted_count must be above 0 so the stored path is not used: %+v", got)
	}
	svc := &releases.Versions{Store: r.store, Vis: fullVisible{r.ws}}
	ctx := reqctx.WithActor(r.ctx, reqctx.Actor{WorkspaceID: r.ws, UserID: r.member, MemberType: "internal"})
	var got releases.Version
	r.tx(t, func(_ context.Context, tx db.Tx) (err error) { got, err = svc.Get(ctx, tx, v.ID); return })
	if live := r.live(t, v.ID); got.Counters.Issues != live.Issues || got.Counters.Done != live.Done || got.Counters.Unresolved != live.Unresolved {
		t.Fatalf("served %+v, live %+v", got.Counters, live)
	}
}

func TestRollupOfAnOrdinaryVersionKeepsRestrictedZero(t *testing.T) {
	r := newRig(t, "ro")
	v := r.add(t, "v", releases.ScopeTeam, &r.t1, nil)
	d := r.issue(t, "d", r.t1, nil, "completed", "k1")
	r.link(t, d, v.ID, "fix")
	r.link(t, r.issue(t, "o", r.t1, nil, "started", "k2"), v.ID, "fix")
	r.owner(t, "UPDATE issues SET deleted_at = now() WHERE id = '%s'", d)
	if _, err := releases.RecomputeVersion(r.ctx, r.h, releases.PgRollups{}, r.ws, v.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.stored(t, v.ID); got != (releases.Counters{Issues: 1, Unresolved: 1}) {
		t.Fatalf("%+v", got)
	}
}
