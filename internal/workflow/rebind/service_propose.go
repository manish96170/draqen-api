package rebind

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// Planner proposes and checks status mappings. Its exported paths authorize themselves with the mandatory Authorizer.
type Planner struct {
	authz    authz.Authorizer
	statuses StatusReader
}

func NewPlanner(a authz.Authorizer, s StatusReader) (*Planner, error) {
	if a == nil || s == nil {
		return nil, ErrBadDeps
	}
	return &Planner{authz: a, statuses: s}, nil
}

func wsOf(ctx context.Context, actor reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if actor.WorkspaceID != uuid.Nil {
		return actor.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}

// Propose is the proposal of the mapping dialog (engine.ProposeStatusMapping of F06 2.2, left to this unit by F06-03): every live status of
// fromWF gets a target in toWF, by category first and then by name. A target of the same category and the same name is same_name, the first
// of the same category by sort key is same_category, and a status whose category the target lacks goes to the target default
// (default_fallback). Needs workflow.read; the proposal names no issue and so needs no issue visibility.
func (p *Planner) Propose(ctx context.Context, q db.Querier, actor reqctx.Actor, fromWF, toWF uuid.UUID) ([]Pair, error) {
	if err := p.authz.Require(ctx, actor, "workflow.read", authz.Scope{}, false); err != nil {
		return nil, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return nil, err
	}
	from, err := p.statuses.Statuses(ctx, q, ws, fromWF)
	if err != nil {
		return nil, err
	}
	to, err := p.statuses.Statuses(ctx, q, ws, toWF)
	if err != nil {
		return nil, err
	}
	if len(from) == 0 || len(to) == 0 {
		return nil, ErrWorkflowNotFound
	}
	return Propose(from, to), nil
}

// Propose is the pure matching behind Planner.Propose; both slices are in sort order.
func Propose(from, to []*engine.Status) []Pair {
	var def *engine.Status
	byCat := map[string][]*engine.Status{}
	for _, t := range to {
		byCat[t.Category] = append(byCat[t.Category], t)
		if t.IsDefault && def == nil {
			def = t
		}
	}
	out := make([]Pair, 0, len(from))
	for _, f := range from {
		pair := Pair{From: f.ID, To: uuid.Nil}
		cands := byCat[f.Category]
		switch {
		case len(cands) > 0:
			pair.To, pair.Basis = cands[0].ID, BasisSameCat
			for _, c := range cands {
				if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(f.Name)) {
					pair.To, pair.Basis = c.ID, BasisSameName
					break
				}
			}
		case def != nil:
			pair.To, pair.Basis = def.ID, BasisDefault
		}
		if pair.To != uuid.Nil {
			out = append(out, pair)
		}
	}
	return out
}
