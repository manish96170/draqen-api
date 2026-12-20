package entitlements_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

var (
	ws = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	t0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

type fakeSource struct {
	snap pe.Snapshot
	err  error
}

func (f *fakeSource) Load(context.Context, uuid.UUID) (pe.Snapshot, error) { return f.snap, f.err }

type fakeMatrix struct {
	m   entitlements.Matrix
	err error
}

func (f *fakeMatrix) Matrix(context.Context) (entitlements.Matrix, error) { return f.m, f.err }

type counter struct{ n map[string]float64 }

func (c *counter) Count(_ context.Context, name string, v float64, _ ...obs.Dim) { c.n[name] += v }

func features() []pe.Feature {
	return []pe.Feature{
		{Key: "rules", Kind: "boolean", Default: raw("false"), Aliases: []string{"automation"}},
		{Key: "sla", Kind: "boolean", Default: raw("false"), Aliases: []string{"feature.sla"}},
		{Key: "teams.max", Kind: "limit", Default: raw("0")},
		{Key: "test.unbounded", Kind: "limit", Default: raw("0")},
		{Key: "rules.runs", Kind: "quota", Default: raw("0")},
		{Key: "support.level", Kind: "enum", Default: raw(`"community"`)},
	}
}

func newSvc(t *testing.T, mut func(*pe.Snapshot)) (*entitlements.Service, *fakeSource, *counter) {
	t.Helper()
	src := &fakeSource{snap: pe.Snapshot{PlanKey: "free", Features: features()}}
	if mut != nil {
		mut(&src.snap)
	}
	cnt := &counter{n: map[string]float64{}}
	s, err := entitlements.New(entitlements.Deps{Source: src, Matrix: &fakeMatrix{m: seedMatrix(t)}, Clock: clock.Fake(t0), Metrics: cnt})
	if err != nil {
		t.Fatal(err)
	}
	return s, src, cnt
}

func TestNewRequiresDeps(t *testing.T) {
	if _, err := entitlements.New(entitlements.Deps{}); err == nil {
		t.Fatal("New without deps must fail")
	}
	var nilSrc *fakeSource
	if _, err := entitlements.New(entitlements.Deps{Source: nilSrc, Matrix: &fakeMatrix{}, Clock: clock.Fake(t0)}); err == nil {
		t.Fatal("typed-nil Source must fail")
	}
}

var errDown = errors.New("store down")

func (c *counter) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
