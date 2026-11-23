package ports

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestKindsClosedAndSentinelsMatchOnlyTheirKind(t *testing.T) {
	sentinels := map[Kind]*Error{KindNotFound: ErrNotFound, KindConflict: ErrConflict, KindUnsupported: ErrUnsupported, KindInvalid: ErrInvalid,
		KindDenied: ErrDenied, KindIntegrity: ErrIntegrity, KindLimit: ErrLimit, KindUnavailable: ErrUnavailable, KindTimeout: ErrTimeout}
	if len(Kinds()) != len(sentinels) {
		t.Fatalf("%d kinds, %d sentinels", len(Kinds()), len(sentinels))
	}
	for _, k := range Kinds() {
		err := fmt.Errorf("wrap: %w", &Error{Kind: k, Port: "p", Op: "o"})
		for k2, s := range sentinels {
			if errors.Is(err, s) != (k == k2) {
				t.Errorf("Is(%s, sentinel %s) wrong", k, k2)
			}
		}
		if KindOf(err) != k {
			t.Errorf("KindOf %s", k)
		}
	}
	if KindOf(errors.New("x")) != "" || KindOf(nil) != "" {
		t.Fatal("KindOf on foreign error must be empty")
	}
}

func TestTransientOnlyUnavailableAndTimeout(t *testing.T) {
	for _, k := range Kinds() {
		if want := k == KindUnavailable || k == KindTimeout; k.Transient() != want {
			t.Errorf("%s transient=%v", k, k.Transient())
		}
	}
}

func TestErrorTextNeverPrintsCause(t *testing.T) {
	const secret = "hunter2-token"
	err := &Error{Kind: KindDenied, Port: "secretstore", Op: "Get", Cause: errors.New("provider said " + secret)}
	if strings.Contains(err.Error(), secret) || strings.Contains(fmt.Sprintf("%v %+v %q", err, err, err), secret) {
		t.Fatalf("cause leaked: %v", err)
	}
	if errors.Unwrap(err) == nil {
		t.Fatal("cause must stay reachable for Unwrap")
	}
	if got := (&Error{Kind: KindInvalid}).Error(); got != "ports: invalid" {
		t.Fatalf("got %q", got)
	}
}

type stuck struct{}

func (stuck) Provider() string                { return "stuck" }
func (stuck) Caps() Caps                      { return Caps{} }
func (stuck) Probe(ctx context.Context) error { select {} }

func TestProbeWithinBoundsABlockedProbe(t *testing.T) {
	start := time.Now()
	err := ProbeWithin(context.Background(), stuck{})
	if !errors.Is(err, ErrTimeout) || time.Since(start) > ProbeTimeout+time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
	if !errors.Is(ProbeWithin(context.Background(), nil), ErrInvalid) {
		t.Fatal("nil adapter must be invalid")
	}
}

func TestValidProvider(t *testing.T) {
	for n, want := range map[string]bool{"aws": true, "s3-compat": true, "": false, "AWS": false, "a b": false, "a_b": false,
		strings.Repeat("a", 33): false} {
		if ValidProvider(n) != want {
			t.Errorf("%q", n)
		}
	}
}

func TestSanitizeHidesProviderCause(t *testing.T) {
	raw := errors.New("token=SECRET-xyz")
	err := Sanitize("p", "Probe", raw)
	if strings.Contains(err.Error(), "SECRET") || !errors.Is(err, ErrUnavailable) || !errors.Is(err, raw) {
		t.Fatalf("unsafe or misclassified: %v", err)
	}
	typed := &Error{Kind: KindDenied, Port: "p"}
	if Sanitize("p", "Probe", typed) != error(typed) || Sanitize("p", "Probe", nil) != nil {
		t.Fatal("typed errors pass through and nil stays nil")
	}
}
