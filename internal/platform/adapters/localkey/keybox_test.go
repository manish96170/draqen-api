package localkey

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

func TestNoncesAreUniqueAndRandom(t *testing.T) {
	f := newFixture(t, "k")
	seen := map[string]bool{}
	for i := 0; i < 3000; i++ {
		_, w, err := f.box.GenerateDEK(bg, "k", nil)
		if err != nil {
			t.Fatal(err)
		}
		n := string(w[headerBytes : headerBytes+nonceBytes])
		if seen[n] {
			t.Fatalf("nonce reused after %d wraps", i)
		}
		seen[n] = true
	}
	_, w1, _ := f.box.GenerateDEK(bg, "k", nil)
	_, w2, _ := f.box.GenerateDEK(bg, "k", nil)
	if bytes.Equal(w1[headerBytes:headerBytes+nonceBytes], w2[headerBytes:headerBytes+nonceBytes]) {
		t.Fatal("nonce reuse")
	}
}

func TestEveryByteOfAWrappedKeyIsAuthenticated(t *testing.T) {
	f := newFixture(t, "k")
	aad := []byte("ctx")
	_, w, _ := f.box.GenerateDEK(bg, "k", aad)
	for i := range w {
		bad := append([]byte(nil), w...)
		bad[i] ^= 0x80
		if _, err := f.box.Unwrap(bg, "k", bad, aad); err == nil {
			t.Fatalf("flip at byte %d accepted", i)
		}
	}
	if _, err := f.box.Unwrap(bg, "k", append(append([]byte(nil), w...), 0), aad); err == nil {
		t.Fatal("trailing byte accepted")
	}
}

func TestRotationKeepsOldKeysAndRewrapMovesThem(t *testing.T) {
	f := newFixture(t, "k")
	plain, w1, _ := f.box.GenerateDEK(bg, "k", []byte("c"))
	if v, err := f.box.Rotate(bg, "k"); err != nil || v != 2 {
		t.Fatalf("%d %v", v, err)
	}
	if got, err := f.box.Unwrap(bg, "k", w1, []byte("c")); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("old version must still open: %v", err)
	}
	_, w2, _ := f.box.GenerateDEK(bg, "k", []byte("c"))
	if w2[4] != 2 || w1[4] != 1 {
		t.Fatalf("new wraps use version %d, old %d", w2[4], w1[4])
	}
	re, err := f.box.Rewrap(bg, "k", "k", w1, []byte("c"))
	if err != nil || re[4] != 2 || bytes.Equal(re[headerBytes:], w1[headerBytes:]) {
		t.Fatalf("rewrap to newest: %v", err)
	}
	if got, err := f.box.Unwrap(bg, "k", re, []byte("c")); err != nil || !bytes.Equal(got, plain) {
		t.Fatal("rewrapped key lost")
	}
	if _, err := f.box.Rotate(bg, "ghost"); ports.KindOf(err) != ports.KindNotFound {
		t.Fatalf("%v", err)
	}
	if _, err := f.box.CreateKEK(bg, "k"); ports.KindOf(err) != ports.KindConflict {
		t.Fatalf("%v", err)
	}
	if !f.box.Caps().Has(keybox.CapRotation) || f.box.Provider() != "localfile" {
		t.Fatal("caps or provider")
	}
}

func TestWrongMasterKeyCannotOpenTheKeyring(t *testing.T) {
	f := newFixture(t, "k")
	_, w, _ := f.box.GenerateDEK(bg, "k", nil)
	other := filepath.Join(t.TempDir(), "m")
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	_ = os.WriteFile(other, []byte(hex.EncodeToString(k)), 0o600)
	b2, err := New(Config{Dir: f.dir, MasterKeyFile: other})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b2.Close() }()
	if _, err := b2.Unwrap(bg, "k", w, nil); ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("%v", err)
	}
	if err := ports.ProbeWithin(bg, b2); ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("probe must notice a wrong master key: %v", err)
	}
	if err := ports.ProbeWithin(bg, f.box); err != nil {
		t.Fatal(err)
	}
}

func TestKeyFileCopiedToAnotherIdOrVersionDoesNotOpen(t *testing.T) {
	f := newFixture(t, "a", "b")
	_, w, _ := f.box.GenerateDEK(bg, "a", nil)
	src, _ := os.ReadFile(filepath.Join(f.dir, fileName("a", 1)))
	dst := filepath.Join(f.dir, fileName("b", 1))
	_ = os.Remove(dst)
	if err := os.WriteFile(dst, src, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.Unwrap(bg, "b", w, nil); ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("%v", err)
	}
}
