package entitlements_test

import (
	"context"
	"testing"
)

func TestFixNegativeAdditionFailsClosed(t *testing.T) {
	e, _, _, _ := newEngine(t, nil)
	if err := e.CheckLimit(context.Background(), ws, "unknown", 1, -1); err == nil {
		t.Fatal("unknown limit bypassed with negative addition")
	}
}

func TestFixRevocationDuringLoad(t *testing.T) {
	e, s, ep, _ := newEngine(t, grant)
	s.hook = func() { s.set(revoke); ep.n.Add(1); e.Invalidate(ws) }
	if e.Has(context.Background(), ws, "rules") {
		t.Fatal("in-flight stale load grants after revocation")
	}
}
