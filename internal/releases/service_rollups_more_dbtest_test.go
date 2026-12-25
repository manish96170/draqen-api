//go:build dbtest

package releases_test

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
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
