package visibility

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

type teamKind int

const (
	teamOmit teamKind = iota
	teamFalse
	teamPin
	teamSet
)

type teamClause struct {
	kind teamKind
	ids  []uuid.UUID
}

func sortIDs(ids []uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return ids
}

// planTeams compiles L1 and the team scope of every allowing L3 cell into one effective team set (note (a) of 01 4.4): omitted when it
// equals all teams, "= $T" when the filter pins T and T is in the set, FALSE when it is not.
func planTeams(ac *ActorContext, p pred, pin uuid.UUID, all bool) teamClause {
	vis := ac.Visible
	if all {
		vis = ac.All
	}
	if pin != uuid.Nil {
		if slices.Contains(vis, pin) {
			return teamClause{teamPin, []uuid.UUID{pin}}
		}
		return teamClause{kind: teamFalse}
	}
	eff := vis
	if ids, restricted := p.teamUnion(); restricted {
		eff = intersect(vis, ids)
	}
	if len(ac.All) == 0 || len(intersect(ac.All, eff)) == len(ac.All) {
		return teamClause{}
	}
	if len(eff) == 0 {
		return teamClause{kind: teamFalse}
	}
	return teamClause{teamSet, sortIDs(slices.Clone(eff))}
}

type l1 struct {
	reg    *Registry
	loader authz.SnapshotLoader
}

// NewL1Teams is the canonical L1 provider (team privacy, 01 4.4); the loader is also what the composer uses for actor snapshots.
func NewL1Teams(loader authz.SnapshotLoader, reg *Registry) LayerProvider {
	return l1{orDefault(reg), loader}
}

func (l1) Layer() Layer { return L1Teams }

func (l l1) Entities() []Entity {
	var out []Entity
	for _, e := range l.reg.Entities() {
		if s, _ := l.reg.Get(e); hasCol(s, authz.ColTeam) {
			out = append(out, e)
		}
	}
	return out
}

// SnapshotLoader lets NewComposer find the loader without a second argument.
func (l l1) SnapshotLoader() authz.SnapshotLoader { return l.loader }

func hasCol(s Spec, c authz.LogicalCol) bool { _, ok := s.Cols[c]; return ok }

func (l1) Fragment(ctx context.Context, _ db.Querier, req Request, snap *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	sh, err := sharedFrom(ctx)
	if err != nil {
		return nil, Meta{}, err
	}
	if !isStaff(snap.MemberType) {
		return nil, Meta{Trivial: true}, nil
	}
	ws, col := req.Actor.WorkspaceID, sh.spec.Cols[authz.ColTeam]
	switch sh.team.kind {
	case teamOmit:
		return nil, Meta{Trivial: true}, nil
	case teamFalse:
		return lit("FALSE"), Meta{}, nil
	case teamPin:
		pin := sh.team.ids[0].String()
		return frag(func(b *sqlb.Builder) string {
			return colSQL(col, req.Alias, ws, b, func(c string) string { return c + " = " + b.Arg(pin) + "::uuid" })
		}), Meta{}, nil
	}
	in := sh.sets.in(sh.team.ids, ws)
	return frag(func(b *sqlb.Builder) string {
		return colSQL(col, req.Alias, ws, b, func(c string) string { return in(c, b) })
	}), Meta{}, nil
}
