package cursorkey

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Keys are assembled at run time so no literal looks like a secret.
func rootKey(tag string) []byte { return bytes.Repeat([]byte(tag), MinRootKey) }

func TestDeriveKeyIsStableAndPurposeSeparated(t *testing.T) {
	r1, _ := New(rootKey("a"))
	r2, _ := New(rootKey("a"))
	k1, err := r1.DeriveKey("cycles")
	k2, _ := r2.DeriveKey("cycles")
	if err != nil || len(k1) != 32 || !bytes.Equal(k1, k2) {
		t.Fatalf("derivation must be stable across rings: %v", err)
	}
	if again, _ := r1.DeriveKey("cycles"); !bytes.Equal(k1, again) {
		t.Fatal("derivation must be stable across calls")
	}
	other, _ := r1.DeriveKey("versions")
	if bytes.Equal(k1, other) {
		t.Fatal("two purposes derived the same key")
	}
	r3, _ := New(rootKey("b"))
	if k3, _ := r3.DeriveKey("cycles"); bytes.Equal(k1, k3) {
		t.Fatal("two root keys derived the same key")
	}
	if bytes.Contains(k1, rootKey("a")[:8]) {
		t.Fatal("the derived key repeats the root key")
	}
}

func TestPurposeIsValidated(t *testing.T) {
	r, _ := New(rootKey("a"))
	for _, p := range []string{"", "Cycles", "a b", "a/b", strings.Repeat("x", maxPurp+1)} {
		if _, err := r.DeriveKey(p); !errors.Is(err, ErrPurpose) {
			t.Errorf("DeriveKey(%q) = %v", p, err)
		}
		if _, err := r.Seal(p, nil, []byte("x")); !errors.Is(err, ErrPurpose) {
			t.Errorf("Seal(%q) = %v", p, err)
		}
	}
}

func TestSealOpenRoundTripAndBinding(t *testing.T) {
	r, _ := New(rootKey("a"))
	tok, err := r.Seal("cycles", []byte("ws1|team1"), []byte(`{"i":1}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Open("cycles", []byte("ws1|team1"), tok)
	if err != nil || string(got) != `{"i":1}` {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := r.Open("cycles", []byte("ws2|team1"), tok); !errors.Is(err, ErrBadToken) {
		t.Errorf("another binding verified: %v", err)
	}
	if _, err := r.Open("cycles", []byte("ws1|team1"), tok+"A"); err == nil {
		t.Error("an extended token verified")
	}
}

func TestDifferentPurposesDoNotVerifyEachOther(t *testing.T) {
	r, _ := New(rootKey("a"))
	tok, _ := r.Seal("cycles", []byte("b"), []byte("p"))
	if _, err := r.Open("versions", []byte("b"), tok); !errors.Is(err, ErrBadToken) {
		t.Fatalf("a cycles cursor verified as versions: %v", err)
	}
}

func TestEditedTokenIsRejectedAtEveryByte(t *testing.T) {
	r, _ := New(rootKey("a"))
	tok, _ := r.Seal("cycles", []byte("b"), []byte("payload"))
	raw := []byte(tok)
	for i := range raw {
		c := append([]byte(nil), raw...)
		if c[i] == 'A' {
			c[i] = 'B'
		} else {
			c[i] = 'A'
		}
		if _, err := r.Open("cycles", []byte("b"), string(c)); err == nil {
			t.Fatalf("a token edited at %d verified", i)
		}
	}
	for _, bad := range []string{"", "!!", "AAAA", tok[:10]} {
		if _, err := r.Open("cycles", []byte("b"), bad); err == nil {
			t.Errorf("Open(%q) succeeded", bad)
		}
	}
}

func TestRotatedKeyIDStillVerifies(t *testing.T) {
	old, _ := New(rootKey("a"))
	tok, _ := old.Seal("cycles", []byte("b"), []byte("p"))
	rotated, err := New(rootKey("b"), rootKey("a"))
	if err != nil {
		t.Fatal(err)
	}
	if rotated.CurrentID() == old.CurrentID() {
		t.Fatal("rotation kept the key id")
	}
	if got, err := rotated.Open("cycles", []byte("b"), tok); err != nil || string(got) != "p" {
		t.Fatalf("a cursor of the previous key must verify: %v", err)
	}
	fresh, _ := rotated.Seal("cycles", []byte("b"), []byte("q"))
	if _, err := old.Open("cycles", []byte("b"), fresh); !errors.Is(err, ErrNoKey) {
		t.Fatalf("a ring without the new key must not open it: %v", err)
	}
	dropped, _ := New(rootKey("b"))
	if _, err := dropped.Open("cycles", []byte("b"), tok); !errors.Is(err, ErrNoKey) {
		t.Fatalf("a retired key must stop verifying: %v", err)
	}
	k, err := rotated.DeriveKeyFor(old.CurrentID(), "cycles")
	want, _ := old.DeriveKey("cycles")
	if err != nil || !bytes.Equal(k, want) {
		t.Fatal("DeriveKeyFor must match the old root key")
	}
}

func TestNewRejectsBadKeys(t *testing.T) {
	if _, err := New([]byte("short")); !errors.Is(err, ErrShortKey) {
		t.Errorf("short: %v", err)
	}
	if _, err := New(rootKey("a"), []byte("short")); !errors.Is(err, ErrShortKey) {
		t.Errorf("short previous: %v", err)
	}
	if _, err := New(rootKey("a"), rootKey("a")); !errors.Is(err, ErrDuplicateKey) {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := New(rootKey("a"), rootKey("b"), rootKey("b")); !errors.Is(err, ErrDuplicateKey) {
		t.Errorf("duplicate previous: %v", err)
	}
}

func TestNothingSecretIsPrinted(t *testing.T) {
	root := rootKey("z")
	r, _ := New(root)
	derived, _ := r.DeriveKey("cycles")
	tok, _ := r.Seal("cycles", []byte("b"), []byte("p"))
	_, e1 := New([]byte("short"))
	_, e2 := r.Open("cycles", []byte("b"), tok+"x")
	_, e3 := r.Open("versions", []byte("b"), tok)
	out := fmt.Sprintf("%v %+v %#v %s %v %v %v %v", r, r, r, r, e1, e2, e3, r.CurrentID())
	for _, s := range []string{string(root), fmt.Sprintf("%x", root), fmt.Sprintf("%x", derived), string(derived)} {
		if strings.Contains(out, s) {
			t.Fatal("a key reached a formatted value")
		}
	}
}

// A raw base64url token whose last character carries unused bits has several spellings of the same bytes; only one may verify.
func TestNonCanonicalTrailingBitsAreRejected(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	r, _ := New(rootKey("a"))
	for _, n := range []int{0, 1, 2, 3, 4, 5} {
		payload := bytes.Repeat([]byte("p"), n)
		tok, _ := r.Seal("cycles", []byte("b"), payload)
		rem := (1 + KeyIDSize + n + 32) % 3
		last := tok[len(tok)-1]
		alts := 0
		for i := 0; i < len(alphabet); i++ {
			c := alphabet[i]
			if c == last {
				continue
			}
			alt := tok[:len(tok)-1] + string(c)
			dec, err := base64.RawURLEncoding.DecodeString(alt)
			orig, _ := base64.RawURLEncoding.DecodeString(tok)
			if err != nil || !bytes.Equal(dec, orig) {
				continue
			}
			alts++
			if _, err := r.Open("cycles", []byte("b"), alt); err == nil {
				t.Fatalf("payload %d (rem %d): alternative spelling verified", n, rem)
			}
		}
		if rem != 0 && alts == 0 {
			t.Fatalf("payload %d (rem %d): no alternative spelling found, test is vacuous", n, rem)
		}
	}
}
