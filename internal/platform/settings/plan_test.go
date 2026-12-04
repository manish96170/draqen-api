package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeEnt struct {
	err   error
	asked []string
}

func (f *fakeEnt) Has(context.Context, uuid.UUID, string) bool                       { return f.err == nil }
func (f *fakeEnt) Limit(context.Context, uuid.UUID, string) (int64, bool)            { return 0, false }
func (f *fakeEnt) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error { return nil }
func (f *fakeEnt) Enum(context.Context, uuid.UUID, string) (string, bool)            { return "", false }
func (f *fakeEnt) Invalidate(uuid.UUID)                                              {}
func (f *fakeEnt) Check(_ context.Context, _ uuid.UUID, key string) error {
	f.asked = append(f.asked, key)
	return f.err
}

// RULE-18: the plan gate runs through feature_key before any SQL; a key with a feature and no entitlements service fails closed.
func TestPlanGateThroughFeatureKey(t *testing.T) {
	ctx := ctxFor(wsA, nil, true)
	s := Source{ScopeWorkspace, wsA}
	denied := errors.New("entitlement required")
	f := &fakeEnt{err: denied}
	e, _ := newEngine(t, mustReg(t, ex), func(d *Deps) { d.Entitlements = f })
	for name, err := range map[string]error{
		"Set":   e.Set(ctx, noSQLTx{}, wsA, "csat.enabled", s, j(`true`), usr),
		"Reset": e.Reset(ctx, noSQLTx{}, wsA, "csat.enabled", s, usr),
		"Lock":  e.Lock(ctx, noSQLTx{}, wsA, "csat.enabled", s, true, usr),
	} {
		if !errors.Is(err, denied) {
			t.Errorf("%s: the entitlement error must come back unchanged: %v", name, err)
		}
	}
	if len(f.asked) != 3 || f.asked[0] != "service_desk" {
		t.Fatalf("asked %v", f.asked)
	}
	n, _ := newEngine(t, mustReg(t, ex), nil)
	if err := n.Set(ctx, noSQLTx{}, wsA, "csat.enabled", s, j(`true`), usr); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("no entitlements service for a gated key must fail closed: %v", err)
	}
}
