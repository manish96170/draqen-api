package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func deny(in ChangeInput, reason string, edge *Edge) *ChangeDecision {
	d := &ChangeDecision{DenyReason: reason, From: in.FromStatusID, To: in.ToStatusID}
	if edge != nil {
		id := edge.ID
		d.TransitionID = &id
	}
	return d
}

// CheckChange is F06 8.2. It locks the target status FOR KEY SHARE (lock-order step 2), checks workflow membership, the mode (RULE-8), the edge
// ACL (RULE-9, RULE-10: never overridable) and then hands the change to the gate evaluator, which runs every applicable gate and the field
// requirements and stages the override and bypass audit rows in tx. The coarse atom issue.transition and the dynamic atom are 01's (RULE-13).
func (s *Service) CheckChange(ctx context.Context, tx db.Tx, in ChangeInput) (*ChangeDecision, error) {
	ws, err := wsOf(ctx, in.Actor)
	if err != nil {
		return nil, err
	}
	v, err := s.view(ctx, tx, ws)
	if err != nil {
		return nil, err
	}
	b, err := s.binding(ctx, tx, v, in.TeamID, in.IssueTypeID)
	if err != nil {
		return nil, err
	}
	if !b.Enabled {
		return deny(in, DenyNotEnabledInTeam, nil), nil
	}
	wf, found, err := s.d.Repo.LockStatus(ctx, tx, ws, in.ToStatusID)
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshot(ctx, tx, v, b.WorkflowID)
	if err != nil {
		return nil, err
	}
	if !found || wf != b.WorkflowID || snap.Status(in.ToStatusID) == nil {
		return deny(in, DenyStatusNotInWorkflow, nil), nil
	}
	edge, reason, err := s.edgeVerdict(ctx, tx, v, snap, in)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		return deny(in, reason, edge), nil
	}
	if !in.Create && in.FromStatusID != nil && *in.FromStatusID == in.ToStatusID {
		return &ChangeDecision{Allowed: true, From: in.FromStatusID, To: in.ToStatusID}, nil
	}
	return s.evaluate(ctx, tx, in, ws, b.WorkflowID, edge)
}

// edgeVerdict applies the mode and the edge ACL of a transition (not of a create, and not of a move into the same status). The edge it returns
// is the one that decided; its id is the TransitionID of the decision.
func (s *Service) edgeVerdict(ctx context.Context, q db.Querier, v view, snap *Snapshot, in ChangeInput) (*Edge, string, error) {
	if in.Create || in.FromStatusID == nil || *in.FromStatusID == in.ToStatusID {
		return nil, "", nil
	}
	exact, wild := snap.Exact(*in.FromStatusID, in.ToStatusID), snap.Wildcard(in.ToStatusID)
	edge := pick(exact, wild)
	if isSystem(in.Actor) {
		return edge, "", nil
	}
	mode, err := s.d.Mode.TransitionMode(ctx, q, v.ws, in.TeamID)
	if err != nil {
		return nil, "", err
	}
	if mode == ModeStrict && edge == nil {
		return nil, DenyTransitionNotAllowed, nil
	}
	if !needsHoldings(edge) {
		return edge, "", nil
	}
	h, err := s.holdings(ctx, q, v.ws, effectiveUser(in.Actor, in.RunAs), in.TeamID)
	if err != nil {
		return nil, "", err
	}
	if !effective(edge, h) {
		return edge, DenyTransitionACL, nil
	}
	return edge, "", nil
}

func (s *Service) evaluate(ctx context.Context, tx db.Tx, in ChangeInput, ws, wf uuid.UUID, edge *Edge) (*ChangeDecision, error) {
	ch := &gates.Change{
		Workspace: ws, TeamID: in.TeamID, IssueID: in.IssueID, IssueTypeID: in.IssueTypeID, WorkflowID: wf, IssueKey: in.IssueKey,
		Create: in.Create, From: in.FromStatusID, To: in.ToStatusID, Actor: in.Actor, RunAs: in.RunAs, Via: in.Via, After: in.After,
		NewComment: in.NewComment, Override: in.Override, BypassGates: in.BypassGates, Run: in.Run, Chunk: in.Chunk, JobID: in.JobID,
	}
	out, err := s.d.Gates.Evaluate(ctx, tx, ch)
	if err != nil {
		return nil, err
	}
	d := &ChangeDecision{
		Allowed: len(out.Failures) == 0, Failures: out.Failures, Overridden: out.Overridden, Bypassed: out.Bypassed,
		CanOverride: out.CanOverride, OverrideRejected: out.OverrideRejected, From: in.FromStatusID, To: in.ToStatusID, Outcome: out, Change: ch,
	}
	if edge != nil {
		id := edge.ID
		d.TransitionID = &id
	}
	return d, nil
}
