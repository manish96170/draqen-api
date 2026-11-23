package keybox

import (
	"bytes"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestGenerateDEKBindsTenantContext(t *testing.T) {
	f := newFake(t)
	aad := []byte(`{"purpose":"issue_key","v":1,"workspace_id":"w1"}`)
	plain, wrapped, err := f.GenerateDEK(ctx, "kek-a", aad)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Unwrap(ctx, "kek-a", wrapped, aad); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("matching context: %v", err)
	}
	for name, other := range map[string][]byte{
		"tenant":  []byte(`{"purpose":"issue_key","v":1,"workspace_id":"w2"}`),
		"purpose": []byte(`{"purpose":"webhook","v":1,"workspace_id":"w1"}`),
		"version": []byte(`{"purpose":"issue_key","v":2,"workspace_id":"w1"}`),
		"empty":   nil,
	} {
		if _, err := f.Unwrap(ctx, "kek-a", wrapped, other); !errors.Is(err, ports.ErrIntegrity) {
			t.Errorf("%s: unwrap accepted %v", name, err)
		}
		if _, err := f.Rewrap(ctx, "kek-a", "kek-b", wrapped, other); !errors.Is(err, ports.ErrIntegrity) {
			t.Errorf("%s: rewrap accepted %v", name, err)
		}
	}
	rew, err := f.Rewrap(ctx, "kek-a", "kek-b", wrapped, aad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Unwrap(ctx, "kek-b", rew, []byte(`{"workspace_id":"w2"}`)); !errors.Is(err, ports.ErrIntegrity) {
		t.Fatalf("rewrapped key lost its context: %v", err)
	}
	if got, err := f.Unwrap(ctx, "kek-b", rew, aad); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("rewrap keeps context: %v", err)
	}
}

func TestEmptyContextEqualsNil(t *testing.T) {
	f := newFake(t)
	_, w, _ := f.GenerateDEK(ctx, "kek-a", []byte{})
	if _, err := f.Unwrap(ctx, "kek-a", w, nil); err != nil {
		t.Fatalf("nil and empty must be equal: %v", err)
	}
}
