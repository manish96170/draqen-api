package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// AllowedMoves is RULE-14: every live, non-hidden status of the workflow except the current one, flagged allowed or denied with its reason. A nil
// FromStatusID (a create picker) flags every status allowed, as a create has no edge. Customer and guest narrowing (issue.reopen semantics, 01)
// is the HTTP layer's: it holds the authorizer, the engine only reports the workflow facts.
func (s *Service) AllowedMoves(ctx context.Context, q db.Querier, in MovesInput) ([]Move, error) {
	ws, err := wsOf(ctx, in.Actor)
	if err != nil {
		return nil, err
	}
	v, err := s.view(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	snap, err := s.bound(ctx, q, v, in.TeamID, in.IssueTypeID)
	if err != nil {
		return nil, err
	}
	hidden, err := s.hidden(ctx, q, v, in.Actor, in.TeamID)
	if err != nil {
		return nil, err
	}
	mode := ModeFree
	if in.FromStatusID != nil && !isSystem(in.Actor) {
		if mode, err = s.d.Mode.TransitionMode(ctx, q, ws, in.TeamID); err != nil {
			return nil, err
		}
	}
	var h *Holdings
	out := make([]Move, 0, len(snap.Statuses))
	for _, st := range snap.Statuses {
		if _, gone := hidden[st.ID]; gone || (in.FromStatusID != nil && st.ID == *in.FromStatusID) {
			continue
		}
		m := Move{ToStatusID: st.ID, Category: st.Category, Allowed: true}
		if in.FromStatusID != nil && !isSystem(in.Actor) {
			if err = s.judgeMove(ctx, q, ws, snap, in, mode, &h, &m); err != nil {
				return nil, err
			}
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Service) judgeMove(ctx context.Context, q db.Querier, ws uuid.UUID, snap *Snapshot, in MovesInput, mode string, h **Holdings, m *Move) error {
	edge := pick(snap.Exact(*in.FromStatusID, m.ToStatusID), snap.Wildcard(m.ToStatusID))
	if edge != nil {
		id := edge.ID
		m.TransitionID, m.Restricted = &id, edge.Restricted
	}
	if mode == ModeStrict && edge == nil {
		m.Allowed, m.Reason = false, DenyTransitionNotAllowed
		return nil
	}
	if !needsHoldings(edge) {
		return nil
	}
	if *h == nil {
		got, err := s.holdings(ctx, q, ws, effectiveUser(in.Actor, in.RunAs), in.TeamID)
		if err != nil {
			return err
		}
		*h = &got
	}
	if !effective(edge, **h) {
		m.Allowed, m.Reason = false, DenyTransitionACL
	}
	return nil
}
