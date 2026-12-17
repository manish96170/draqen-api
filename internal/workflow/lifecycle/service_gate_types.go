package lifecycle

import (
	"context"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// GateTypes lists the registry of gate types the editor offers: the gate_types rows that the gate registry implements (role_in is the
// transition ACL and has no gate type, so it is not listed), with Available false when the workspace plan lacks the entitlement of the type.
// Needs gate.read.
func (s *Service) GateTypes(ctx context.Context, q db.Querier, actor reqctx.Actor) ([]GateType, error) {
	if err := s.d.Authz.Require(ctx, actor, "gate.read", authz.Scope{}, false); err != nil {
		return nil, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := s.d.Store.GateTypes(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]GateType, 0, len(rows))
	for _, g := range rows {
		if !s.d.Registry.Known(g.Key) {
			continue
		}
		g.Available = g.RequiresEntitlement == nil || s.d.Entitlements.Has(ctx, ws, *g.RequiresEntitlement)
		out = append(out, g)
	}
	return out, nil
}

// GatesRegistry adapts *gates.Registry to Registry.
type GatesRegistry struct{ R *gates.Registry }

func (g GatesRegistry) Known(key string) bool { _, ok := g.R.Get(key); return ok }
