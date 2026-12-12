//go:build dbtest

package gates_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestPgLoaderReadsExactAndWildcardEdges(t *testing.T) {
	r := newRig(t, "a")
	from := id("as1")
	r.read(t, r.ws, func(ctx context.Context, q db.Querier) error {
		exact, wild, err := gates.PgLoader{}.Load(ctx, q, r.ws, id("awf"), &from, id("as2"))
		if err != nil {
			return err
		}
		if exact == nil || len(exact.Gates) != 1 || exact.Gates[0].ID != id("ag1") || exact.Gates[0].MessageI18n["en"] != "Say why" || exact.Gates[0].Position != 2 {
			t.Errorf("exact %+v", exact)
		}
		if wild == nil || len(wild.Gates) != 1 || wild.Gates[0].ID != id("ag2") {
			t.Errorf("wild %+v (the disabled gate must not load)", wild)
		}
		// a create has no from: only the wildcard edge matches
		exact, wild, err = gates.PgLoader{}.Load(ctx, q, r.ws, id("awf"), nil, id("as2"))
		if err != nil || exact != nil || wild == nil {
			t.Errorf("create: %+v %+v %v", exact, wild, err)
		}
		return nil
	})
}

func TestPgLoaderEvaluatesEndToEnd(t *testing.T) {
	r := newRig(t, "e")
	from := id("es1")
	s, err := gates.NewEvaluator(gates.Launch(gates.Deps{GitLinks: fakeLinks{}}), gates.PgLoader{}, fakeMatcher{}, fakePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	r.read(t, r.ws, func(ctx context.Context, q db.Querier) error {
		ch := change()
		ch.Workspace, ch.WorkflowID, ch.From, ch.To = r.ws, id("ewf"), &from, id("es2")
		out, err := s.Evaluate(ctx, q, ch)
		if err != nil {
			return err
		}
		if len(out.Failures) != 2 || out.Failures[0].GateID != id("eg2") || out.Failures[1].Message != "Say why" {
			t.Errorf("%+v", out.Failures)
		}
		return nil
	})
}

// RLS: another workspace's transaction cannot load these edges even with the right ids.
func TestPgLoaderIsTenantIsolated(t *testing.T) {
	r := newRig(t, "i")
	other := id("iother")
	r.seed(t, other, "iother")
	from := id("is1")
	r.read(t, other, func(ctx context.Context, q db.Querier) error {
		exact, wild, err := gates.PgLoader{}.Load(ctx, q, r.ws, id("iwf"), &from, id("is2"))
		if err != nil || exact != nil || wild != nil {
			t.Errorf("foreign workspace read: %+v %+v %v", exact, wild, err)
		}
		return nil
	})
}
