package tenantkms

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

var bg = context.Background()

func TestSealOpenRoundTrip(t *testing.T) {
	r := newRig(t)
	s, err := r.svc.Seal(bg, place(wsA), "pii", []byte("hello"))
	if err != nil || s.Gen != 1 || s.WorkspaceID != wsA || s.Purpose != "pii" {
		t.Fatalf("seal: %+v %v", s, err)
	}
	if bytes.Contains(s.Data, []byte("hello")) {
		t.Fatal("plaintext visible in Data")
	}
	got, err := r.svc.Open(bg, place(wsA), "pii", s)
	if err != nil || string(got) != "hello" {
		t.Fatalf("open: %q %v", got, err)
	}
}

func TestOpenRefusals(t *testing.T) {
	r := newRig(t)
	pa, pb := place(wsA), place(wsB)
	s, _ := r.svc.Seal(bg, pa, "pii", []byte("x"))
	if _, err := r.svc.Seal(bg, pb, "pii", []byte("y")); err != nil {
		t.Fatal(err)
	}
	forged := s
	forged.WorkspaceID = wsB
	short := s
	short.Data = s.Data[:5]
	flip := s
	flip.Data = append([]byte(nil), s.Data...)
	flip.Data[len(flip.Data)-1] ^= 1
	badGen := s
	badGen.Gen = 2
	zero := s
	zero.Gen = 0
	repurposed := s
	repurposed.Purpose = "other"
	cases := map[string]func() error{
		"other company": func() error { _, err := r.svc.Open(bg, pb, "pii", s); return err },
		"forged ws":     func() error { _, err := r.svc.Open(bg, pb, "pii", forged); return err },
		"wrong purpose": func() error { _, err := r.svc.Open(bg, pa, "other", s); return err },
		"relabelled":    func() error { _, err := r.svc.Open(bg, pa, "other", repurposed); return err },
		"wrong version": func() error { _, err := r.svc.Open(bg, pa, "pii", badGen); return err },
		"gen zero":      func() error { _, err := r.svc.Open(bg, pa, "pii", zero); return err },
		"truncated":     func() error { _, err := r.svc.Open(bg, pa, "pii", short); return err },
		"bit flip":      func() error { _, err := r.svc.Open(bg, pa, "pii", flip); return err },
		"nil data": func() error {
			_, err := r.svc.Open(bg, pa, "pii", Sealed{WorkspaceID: wsA, Purpose: "pii", Gen: 1})
			return err
		},
		"empty purpose": func() error { _, err := r.svc.Open(bg, pa, "", s); return err },
		"reserved":      func() error { _, err := r.svc.Open(bg, pa, ReservedPurpose, s); return err },
	}
	for name, f := range cases {
		if err := f(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := r.svc.Open(bg, pb, "pii", s); !errors.Is(err, ports.ErrIntegrity) {
		t.Errorf("other company kind: %v", err)
	}
}

func TestKeyWrapBoundToCompany(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Seal(bg, place(wsA), "pii", []byte("x")); err != nil {
		t.Fatal(err)
	}
	w := r.store.Snapshot(wsA).Wrapped[1]
	good, _ := Context{WorkspaceID: wsA, Purpose: ReservedPurpose, Gen: 1}.Encode()
	other, _ := Context{WorkspaceID: wsB, Purpose: ReservedPurpose, Gen: 1}.Encode()
	if k, err := r.box.Unwrap(bg, sharedKEK, w, good); err != nil || len(k) != 32 {
		t.Fatalf("own context: %v", err)
	}
	for name, aad := range map[string][]byte{"other company": other, "nil": nil, "empty": {}} {
		if _, err := r.box.Unwrap(bg, sharedKEK, w, aad); !errors.Is(err, ports.ErrIntegrity) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPlaintextBoundsAndEmpty(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Seal(bg, place(wsA), "p", make([]byte, MaxPlaintextBytes+1)); err == nil {
		t.Error("oversize accepted")
	}
	s, err := r.svc.Seal(bg, place(wsA), "p", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.svc.Open(bg, place(wsA), "p", s); err != nil || len(got) != 0 {
		t.Errorf("empty plaintext: %v %v", got, err)
	}
}

func TestOpenDoesNotCreateKeys(t *testing.T) {
	r := newRig(t)
	_, err := r.svc.Open(bg, place(wsA), "p", Sealed{WorkspaceID: wsA, Purpose: "p", Gen: 1, Data: make([]byte, 40)})
	if !errors.Is(err, ErrUnknownGen) {
		t.Fatalf("got %v", err)
	}
	if len(r.store.Snapshot(wsA).Wrapped) != 0 {
		t.Fatal("Open created a key")
	}
}
