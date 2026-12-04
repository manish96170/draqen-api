//go:build dbtest

package audit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// poison makes a workspace whose chain cannot be sealed (a row with no canonical form).
func poison(t *testing.T, e *env) uuid.UUID {
	t.Helper()
	ws := uuid.New()
	e.seed(t, ws, 1, 1)
	e.attack(t, `UPDATE audit_log SET metadata = '{"v":1.5}' WHERE workspace_id = $1`, ws)
	return ws
}

// More failing workspaces than the page size never starve the healthy ones behind them, for the sealer and for the anchor writer, and a failing
// workspace keeps being reported.
func TestFailingWorkspacesDoNotStarveOthers(t *testing.T) {
	r := newRig(t)
	e := r.e
	ctx := context.Background()
	var bad []uuid.UUID
	for range 4 {
		bad = append(bad, poison(t, e))
	}
	good := uuid.New()
	e.seed(t, good, 2, 1)
	failed := map[uuid.UUID]bool{}
	s, err := audit.NewSealer(e.openDB(t), audit.Config{MaxWorkspaces: 1, Clock: r.clk, WorkspaceError: func(ws uuid.UUID, _ error) { failed[ws] = true }})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Run(ctx)
	if err == nil || res.Failed < 4 {
		t.Fatalf("the failures must be reported: %+v %v", res, err)
	}
	for _, b := range bad {
		if !failed[b] {
			t.Errorf("failing workspace %s not reported", b)
		}
	}
	if e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, good) != 2 {
		t.Fatal("the healthy workspace stayed unsealed behind 4 failing ones with a page of 1")
	}
	a, err := audit.NewAnchorer(e.openDB(t), audit.AnchorConfig{Config: audit.Config{MaxWorkspaces: 1, Clock: r.clk}, Store: r.store, Retention: audit.MinRetention})
	if err != nil {
		t.Fatal(err)
	}
	var conflicting []uuid.UUID
	for range 3 {
		ws := uuid.New()
		r.seal(t, ws, 1)
		if _, err := r.store.Put(ctx, objectstore.Audit, "anchors/"+ws.String()+"/2026/12/03/10.json", strings.NewReader("planted"), objectstore.PutOpts{}); err != nil {
			t.Fatal(err)
		}
		conflicting = append(conflicting, ws)
	}
	healthy := uuid.New()
	r.seal(t, healthy, 2)
	res, err = a.Run(ctx)
	if err == nil || res.Failed < 3 {
		t.Fatalf("conflicting anchors must be reported: %+v %v", res, err)
	}
	if r.anchorStatus(t, healthy) != "written" {
		t.Fatal("the healthy workspace was not anchored behind 3 conflicting ones with a page of 1")
	}
	for _, ws := range conflicting {
		if r.anchorStatus(t, ws) != "failed" {
			t.Errorf("conflicting workspace %s: %q", ws, r.anchorStatus(t, ws))
		}
	}
}
