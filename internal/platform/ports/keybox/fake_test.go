package keybox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

var ctx = context.Background()

func newFake(t *testing.T) *Fake {
	t.Helper()
	f, err := NewFake("kek-a", "kek-b")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestKnownCapsMatchSpec(t *testing.T) {
	var got []string
	for _, c := range KnownCaps() {
		got = append(got, string(c))
	}
	if strings.Join(got, " ") != "hsm audit_trail rotation multi_region" {
		t.Fatalf("got %v", got)
	}
	if err := newFake(t).Caps().Validate(KnownCaps(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestWrapUnwrapRoundTripAndRewrap(t *testing.T) {
	f := newFake(t)
	plain, wrapped, err := f.GenerateDEK(ctx, "kek-a", nil)
	if err != nil || len(plain) != DEKBytes || bytes.Contains(wrapped, plain) {
		t.Fatalf("generate: len=%d err=%v", len(plain), err)
	}
	got, err := f.Unwrap(ctx, "kek-a", wrapped, nil)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("unwrap: %v", err)
	}
	rew, err := f.Rewrap(ctx, "kek-a", "kek-b", wrapped, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Unwrap(ctx, "kek-b", rew, nil); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("unwrap after rewrap: %v", err)
	}
	if _, err := f.Unwrap(ctx, "kek-a", rew, nil); !errors.Is(err, ports.ErrIntegrity) {
		t.Fatalf("old KEK must not open rewrapped key: %v", err)
	}
}

func TestAADMismatchTamperAndUnknownKEKFail(t *testing.T) {
	f := newFake(t)
	_, wrapped, _ := f.GenerateDEK(ctx, "kek-a", nil)
	if _, err := f.Unwrap(ctx, "kek-a", wrapped, []byte("other")); !errors.Is(err, ports.ErrIntegrity) {
		t.Fatalf("aad mismatch: %v", err)
	}
	if _, err := f.Rewrap(ctx, "kek-a", "kek-b", wrapped, []byte("other")); !errors.Is(err, ports.ErrIntegrity) {
		t.Fatalf("rewrap aad mismatch: %v", err)
	}
	bad := append([]byte(nil), wrapped...)
	bad[len(bad)-1] ^= 1
	for name, w := range map[string][]byte{"tampered": bad, "short": wrapped[:5], "nil": nil} {
		if _, err := f.Unwrap(ctx, "kek-a", w, nil); !errors.Is(err, ports.ErrIntegrity) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, err := range []error{
		func() error { _, _, e := f.GenerateDEK(ctx, "nope", nil); return e }(),
		func() error { _, e := f.Unwrap(ctx, "nope", wrapped, nil); return e }(),
		func() error { _, e := f.Rewrap(ctx, "kek-a", "nope", wrapped, nil); return e }(),
		func() error { _, e := f.Rewrap(ctx, "nope", "kek-a", wrapped, nil); return e }(),
	} {
		if !errors.Is(err, ports.ErrNotFound) {
			t.Errorf("unknown KEK: %v", err)
		}
	}
	if _, _, err := f.GenerateDEK(ctx, "", nil); !errors.Is(err, ports.ErrInvalid) {
		t.Errorf("empty id: %v", err)
	}
	if _, err := NewFake("a\nb"); !errors.Is(err, ports.ErrInvalid) {
		t.Errorf("control char id: %v", err)
	}
}

func TestDeterministicAndCopies(t *testing.T) {
	p1, w1, _ := newFake(t).GenerateDEK(ctx, "kek-a", nil)
	p2, w2, _ := newFake(t).GenerateDEK(ctx, "kek-a", nil)
	if !bytes.Equal(p1, p2) || !bytes.Equal(w1, w2) {
		t.Fatal("same call order must give the same bytes")
	}
	f := newFake(t)
	_, w, _ := f.GenerateDEK(ctx, "kek-a", nil)
	u, _ := f.Unwrap(ctx, "kek-a", w, nil)
	clear(u)
	if u2, err := f.Unwrap(ctx, "kek-a", w, nil); err != nil || bytes.Equal(u2, u) {
		t.Fatalf("result must be a fresh slice: %v", err)
	}
}

func TestNoKeyMaterialInErrorsOrFormatting(t *testing.T) {
	f := newFake(t)
	plain, wrapped, _ := f.GenerateDEK(ctx, "kek-a", nil)
	_, err := f.Unwrap(ctx, "kek-a", wrapped, []byte("other"))
	out := fmt.Sprintf("%v %+v %#v %v", f, f, f, err)
	for _, secret := range []string{string(plain), string(wrapped), fmt.Sprintf("%x", plain), fmt.Sprintf("%v", plain)} {
		if strings.Contains(out, secret) {
			t.Fatalf("key material in %q", out)
		}
	}
}

func TestConcurrentUseIsRaceFree(t *testing.T) {
	f := newFake(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, w, _ := f.GenerateDEK(ctx, "kek-a", nil)
			r, _ := f.Rewrap(ctx, "kek-a", "kek-b", w, nil)
			if u, err := f.Unwrap(ctx, "kek-b", r, nil); err != nil || !bytes.Equal(u, p) {
				t.Error("round trip under concurrency")
			}
		}()
	}
	wg.Wait()
}

func TestCancelledContext(t *testing.T) {
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := newFake(t).GenerateDEK(c, "kek-a", nil); !errors.Is(err, ports.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}
