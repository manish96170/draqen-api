package tenantkms

import (
	"bytes"
	"errors"
	"testing"
)

func TestShred(t *testing.T) {
	r := newRig(t)
	pa, pb := place(wsA), place(wsB)
	s, _ := r.svc.Seal(bg, pa, "pii", []byte("x"))
	sb, _ := r.svc.Seal(bg, pb, "pii", []byte("y"))
	_, _ = r.svc.Rotate(bg, pa)
	if _, err := r.svc.DataKey(bg, pa, 1); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Shred(bg, pa); err != nil {
		t.Fatal(err)
	}
	rec := r.store.Snapshot(wsA)
	if !rec.Shredded || len(rec.Wrapped) != 2 {
		t.Fatalf("record %+v", rec)
	}
	for g, w := range rec.Wrapped {
		if len(w) == 0 || !bytes.Equal(w, make([]byte, len(w))) {
			t.Errorf("gen %d not zeroed", g)
		}
	}
	if len(r.svc.cache.m) != 1 {
		t.Errorf("cache keeps company A keys: %d entries", len(r.svc.cache.m))
	}
	fresh, _ := New(Config{Box: r.box, Store: r.store, Clock: r.clk, SharedKEK: sharedKEK})
	for name, svc := range map[string]*Service{"same": r.svc, "other process": fresh} {
		if _, err := svc.Open(bg, pa, "pii", s); !errors.Is(err, ErrShredded) {
			t.Errorf("%s open: %v", name, err)
		}
		if _, err := svc.Seal(bg, pa, "pii", nil); !errors.Is(err, ErrShredded) {
			t.Errorf("%s seal: %v", name, err)
		}
		if _, err := svc.DataKey(bg, pa, 1); !errors.Is(err, ErrShredded) {
			t.Errorf("%s datakey: %v", name, err)
		}
	}
	if got, err := r.svc.Open(bg, pb, "pii", sb); err != nil || string(got) != "y" {
		t.Errorf("company B hurt: %v", err)
	}
	if err := r.svc.Shred(bg, pa); err != nil {
		t.Errorf("not idempotent: %v", err)
	}
}

func TestShredWithoutKeysBlocksFutureKeys(t *testing.T) {
	r := newRig(t)
	if err := r.svc.Shred(bg, place(wsB)); err != nil {
		t.Fatal(err)
	}
	fresh, _ := New(Config{Box: r.box, Store: r.store, SharedKEK: sharedKEK})
	if _, err := fresh.Seal(bg, place(wsB), "p", nil); !errors.Is(err, ErrShredded) {
		t.Fatalf("seal after pre-shred: %v", err)
	}
}
