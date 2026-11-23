package tenantkms

import (
	"bytes"
	"context"
	"errors"
	"github.com/google/uuid"
	"slices"
	"sync"
	"testing"
)

func TestRotateKeepsContentAndContext(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	old, _ := r.svc.Seal(bg, p, "pii", []byte("v1"))
	oldData := slices.Clone(old.Data)
	before := slices.Clone(r.store.Snapshot(wsA).Wrapped[1])
	n, err := r.svc.Rotate(bg, p)
	if err != nil || n != 2 {
		t.Fatalf("rotate: %d %v", n, err)
	}
	if !bytes.Equal(old.Data, oldData) {
		t.Fatal("content changed")
	}
	if got, err := r.svc.Open(bg, p, "pii", old); err != nil || string(got) != "v1" {
		t.Fatalf("old after rotate: %q %v", got, err)
	}
	cur, _ := r.svc.Seal(bg, p, "pii", []byte("v2"))
	if cur.Gen != 2 {
		t.Fatalf("new gen %d", cur.Gen)
	}
	rec := r.store.Snapshot(wsA)
	if bytes.Equal(rec.Wrapped[1], before) {
		t.Error("wrapped key not re-wrapped")
	}
	aad, _ := Context{WorkspaceID: wsA, Purpose: ReservedPurpose, Gen: 1}.Encode()
	if _, err := r.box.Unwrap(bg, sharedKEK, rec.Wrapped[1], aad); err != nil {
		t.Errorf("rewrap lost context: %v", err)
	}
	other, _ := Context{WorkspaceID: wsB, Purpose: ReservedPurpose, Gen: 1}.Encode()
	if _, err := r.box.Unwrap(bg, sharedKEK, rec.Wrapped[1], other); err == nil {
		t.Error("rewrapped key opens with another company")
	}
}

func TestRotateMovesKEKAndFailsAtomically(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	s, _ := r.svc.Seal(bg, p, "pii", []byte("x"))
	p.KMSMode, p.KMSKeyRef = "company_cmk", "kek-cmk"
	if _, err := r.svc.Rotate(bg, p); err != nil {
		t.Fatal(err)
	}
	if rec := r.store.Snapshot(wsA); rec.KEK != "kek-cmk" || rec.Current != 2 {
		t.Fatalf("record %+v", rec)
	}
	if got, err := r.svc.Open(bg, p, "pii", s); err != nil || string(got) != "x" {
		t.Fatalf("open after kek move: %v", err)
	}
	snap := r.store.Snapshot(wsA)
	p.KMSKeyRef = "kek-missing"
	if _, err := r.svc.Rotate(bg, p); err == nil {
		t.Fatal("rotate to unknown KEK succeeded")
	}
	if got := r.store.Snapshot(wsA); got.Version != snap.Version || got.Current != 2 {
		t.Fatal("partial rotate was saved")
	}
}

func TestRotateFreshCompanyAndShredded(t *testing.T) {
	r := newRig(t)
	if n, err := r.svc.Rotate(bg, place(wsA)); err != nil || n != 2 {
		t.Fatalf("fresh rotate %d %v", n, err)
	}
	_ = r.svc.Shred(bg, place(wsA))
	if _, err := r.svc.Rotate(bg, place(wsA)); !errors.Is(err, ErrShredded) {
		t.Fatalf("rotate after shred: %v", err)
	}
}

type conflictStore struct {
	*MemStore
	fail int
}

func (c *conflictStore) Save(ctx2 context.Context, ws uuid.UUID, rec Record) error {
	if c.fail != 0 {
		if c.fail > 0 {
			c.fail--
		}
		return ErrConflict
	}
	return c.MemStore.Save(ctx2, ws, rec)
}

func TestSaveConflictRetriesThenFails(t *testing.T) {
	cs := &conflictStore{MemStore: &MemStore{}, fail: 2}
	r := newRig(t, func(c *Config) { c.Store = cs })
	if _, err := r.svc.Seal(bg, place(wsA), "p", []byte("x")); err != nil {
		t.Fatalf("2 conflicts: %v", err)
	}
	cs.fail = -1
	if _, err := r.svc.Rotate(bg, place(wsA)); err == nil {
		t.Fatal("endless conflict succeeded")
	}
}

func TestConcurrentSealOpenRotate(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%4 == 0 {
				if _, err := r.svc.Rotate(bg, p); err != nil {
					t.Error(err)
				}
				return
			}
			s, err := r.svc.Seal(bg, p, "pii", []byte("x"))
			if err != nil {
				t.Error(err)
				return
			}
			if got, err := r.svc.Open(bg, p, "pii", s); err != nil || string(got) != "x" {
				t.Errorf("open %v", err)
			}
		}()
	}
	wg.Wait()
}
