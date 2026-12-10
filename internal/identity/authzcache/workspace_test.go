package authzcache

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWorkspaceBuildsOnceThenHits(t *testing.T) {
	r := newRig(t, nil)
	for range 3 {
		s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
		if err != nil {
			t.Fatal(err)
		}
		if s.WorkspaceID != wsA || s.RolesEpoch != 5 || len(s.Roles) != 2 || len(s.Roles[1].Cells) != 1 {
			t.Fatalf("snapshot: %+v", s)
		}
	}
	if n := r.q.count("roles"); n != 1 {
		t.Errorf("roles read %d times, want 1", n)
	}
	if r.rec.get(KindWorkspace, OpHit) != 2 || r.rec.get(KindWorkspace, OpMiss) != 1 {
		t.Errorf("events: %v", r.rec.n)
	}
}

func TestWorkspaceEpochBumpReloads(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err != nil {
		t.Fatal(err)
	}
	r.q.with(wsA, func(w *fakeWS) {
		w.roles++
		w.cellRows = append(w.cellRows, []any{id(32), rDev, "issue.update", "allow", []byte(nil), "workspace", (*uuid.UUID)(nil), (*time.Time)(nil)})
	})
	s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if err != nil || s.RolesEpoch != 6 || len(s.Roles[1].Cells) != 2 {
		t.Fatalf("after the bump: %+v %v", s, err)
	}
	if n := r.q.count("roles"); n != 2 {
		t.Errorf("roles read %d times, want 2", n)
	}
}

func TestWorkspaceKeyHasTheTenant(t *testing.T) {
	r := newRig(t, nil)
	r.q.with(wsB, func(w *fakeWS) { w.roleRows = w.roleRows[:1]; w.cellRows = nil })
	a, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.l.Workspace(r.ctx(wsB), r.q, wsB)
	if err != nil {
		t.Fatal(err)
	}
	if b.WorkspaceID != wsB || len(b.Roles) != 1 || len(a.Roles) != 2 {
		t.Errorf("same epoch, two tenants: A %d roles, B %d roles (%v)", len(a.Roles), len(b.Roles), b.WorkspaceID)
	}
}

func TestWorkspaceTransactionOfAnotherTenantIsRefused(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsB); !errors.Is(err, ErrTenantMismatch) {
		t.Fatalf("got %v, want ErrTenantMismatch", err)
	}
	if n := r.q.count("probe"); n != 0 {
		t.Errorf("a refused call read the database %d times", n)
	}
}

func TestWorkspaceStatusIsReadEveryTime(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err != nil {
		t.Fatal(err)
	}
	r.q.with(wsA, func(w *fakeWS) { w.status = "suspended" })
	s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if err != nil || s.Status != "suspended" || r.q.count("roles") != 1 {
		t.Errorf("status %q err %v roles reads %d: the status has no epoch and must not come from the cache", s.Status, err, r.q.count("roles"))
	}
}

func TestWorkspaceResultIsAPrivateCopy(t *testing.T) {
	r := newRig(t, nil)
	s, _ := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	s.Roles[1].Cells[0].Atom = "tampered"
	s.Roles = nil
	again, _ := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if len(again.Roles) != 2 || again.Roles[1].Cells[0].Atom != "issue.read" {
		t.Errorf("a caller changed the cached snapshot: %+v", again.Roles)
	}
}

func TestWorkspaceWritingTransactionNeverSharesTheCache(t *testing.T) {
	r := newRig(t, nil)
	for range 2 {
		if _, err := r.l.Workspace(r.wctx(wsA), r.q, wsA); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.q.count("roles"); n != 2 {
		t.Errorf("a writing transaction read the roles %d times, want 2 (no cache)", n)
	}
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err != nil || r.q.count("roles") != 3 {
		t.Errorf("a writing transaction filled the shared cache: roles reads %d", r.q.count("roles"))
	}
}

func TestWorkspaceStaleEpochIsRefused(t *testing.T) {
	r := newRig(t, nil)
	r.q.with(wsA, func(w *fakeWS) { w.roles = 3 })
	ti := authzTx(wsA, r.q, 5, 1)
	if _, err := r.l.Workspace(ti, r.q, wsA); !errors.Is(err, ErrEpochRewound) {
		t.Errorf("got %v, want ErrEpochRewound", err)
	}
}
