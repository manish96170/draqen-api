//go:build dbtest

package releases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/releases"
)

func TestInsertGetRoundTripAndUniqueNames(t *testing.T) {
	r := newRig(t, "a")
	v := r.add(t, "v1.0", releases.ScopeTeam, &r.t1, nil)
	if v.State != releases.StatePlanned || v.Version != 1 || v.Origin != "native" || v.ReleaseID != nil || v.TeamID == nil || *v.TeamID != r.t1 {
		t.Fatalf("inserted %+v", v)
	}
	// RULE-22: case-insensitive within the scope; the same name in another team, in a project and in the workspace is a different scope.
	dup := func(name string, scope releases.ScopeType, team, proj *uuid.UUID) error {
		return r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
			_, err := r.store.Insert(ctx, tx, releases.NewVersion{ID: uuid.New(), WorkspaceID: r.ws, ScopeType: scope, TeamID: team, ProjectID: proj, Name: name, SortKey: "zz"})
			return err
		})
	}
	if err := dup("V1.0", releases.ScopeTeam, &r.t1, nil); !errors.Is(err, releases.ErrNameTaken) {
		t.Fatalf("case-insensitive duplicate: %v", err)
	}
	for name, f := range map[string]func() error{
		"other team": func() error { return dup("v1.0", releases.ScopeTeam, &r.t2, nil) },
		"project":    func() error { return dup("v1.0", releases.ScopeProject, nil, &r.p1) },
		"workspace":  func() error { return dup("v1.0", releases.ScopeWorkspace, nil, nil) },
		"other proj": func() error { return dup("v1.0", releases.ScopeProject, nil, &r.p2) },
	} {
		if err := f(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := dup("n", releases.ScopeTeam, ptr(uuid.New()), nil); !errors.Is(err, releases.ErrScopeTarget) {
		t.Fatalf("unknown team: %v", err)
	}
	// the database CHECK mirrors the scope rule of ValidateScope
	if err := dup("n2", releases.ScopeTeam, nil, nil); err == nil {
		t.Fatal("a team version without a team was accepted by the database")
	}
}

func TestUpdateVersionsConflictAndDeletedNameIsFree(t *testing.T) {
	r := newRig(t, "b")
	v := r.add(t, "v1", releases.ScopeWorkspace, nil, nil)
	name := "renamed"
	state := releases.StateInProgress
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		u, err := r.store.Update(ctx, tx, r.ws, v.ID, 1, releases.Change{Name: &name, State: &state, Description: releases.Opt[string]{Set: true, Val: &name}})
		if err != nil || u.Version != 2 || u.Name != name || u.State != state || u.Description == nil {
			t.Fatalf("update: %v %+v", err, u)
		}
		return nil
	})
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Update(ctx, tx, r.ws, v.ID, 1, releases.Change{Name: &name})
		return err
	})
	if !errors.Is(err, releases.ErrVersionConflict) {
		t.Fatalf("stale version: %v", err)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		if err := r.store.SoftDelete(ctx, tx, r.ws, v.ID); err != nil {
			return err
		}
		if _, err := r.store.Get(ctx, tx, r.ws, v.ID); !errors.Is(err, releases.ErrNotFound) {
			t.Fatalf("get after delete: %v", err)
		}
		return nil
	})
	r.add(t, name, releases.ScopeWorkspace, nil, nil) // the unique index is partial: the name of a deleted version is free again
}

func TestSoftDeleteDropsLinksAndPublishedReleaseBlocks(t *testing.T) {
	r := newRig(t, "c")
	v := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil)
	issue := r.issue(t, "one", r.t1, nil, "started", "a")
	r.link(t, issue, v.ID, "fix")
	rel := id("c-release")
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO releases (id, workspace_id, version_id, title, slug, status) VALUES ('%s', '%s', '%s', 'R', 'r-c', 'published')`, r.ws, rel, r.ws, v.ID))
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error { return r.store.SoftDelete(ctx, tx, r.ws, v.ID) })
	if !errors.Is(err, releases.ErrReleasePublished) {
		t.Fatalf("published release: %v", err)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		got, err := r.store.Get(ctx, tx, r.ws, v.ID)
		if err != nil || got.ReleaseID == nil || *got.ReleaseID != rel {
			t.Fatalf("release id of the version: %v %+v", err, got.ReleaseID)
		}
		return nil
	})
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false); UPDATE releases SET status = 'unpublished' WHERE id = '%s'`, r.ws, rel))
	r.tx(t, func(ctx context.Context, tx db.Tx) error { return r.store.SoftDelete(ctx, tx, r.ws, v.ID) })
	var n int
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM issue_versions WHERE workspace_id = $1 AND version_id = $2", r.ws, v.ID).Scan(&n)
	})
	if n != 0 {
		t.Fatalf("%d links survived the delete (RULE-27)", n)
	}
}
