package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// checkRebind applies RULE-29 to one changed row. While a rebind job of the row is queued or running every edit of the binding is refused
// (409 rebind_in_progress). A workflow change with issues outside the new workflow needs a complete status_mapping, else 409
// workflow.unmapped_issues with required_mapping; with it the row keeps its old workflow now (the job switches it with its last batch).
func (s *Service) checkRebind(ctx context.Context, q db.Querier, ws, team uuid.UUID, idx int, it ItemInput, c *change, rebinds *int) error {
	running, err := s.d.Store.RebindActive(ctx, q, ws, team, it.IssueTypeID)
	if err != nil {
		return err
	}
	if running {
		return rebindRunning(it.IssueTypeID)
	}
	if c.Old.WorkflowID == c.Row.WorkflowID {
		return nil
	}
	used, err := s.d.Rebinds.Used(ctx, q, ws, team, it.IssueTypeID, c.Row.WorkflowID)
	if err != nil {
		return err
	}
	if len(used) == 0 {
		return nil
	}
	targets, err := s.targets(ctx, q, ws, c.Row.WorkflowID)
	if err != nil {
		return err
	}
	if miss := rebind.Unmapped(it.IssueTypeID, used, it.StatusMapping, targets); len(miss) > 0 {
		return UnmappedProblem(miss)
	}
	if *rebinds++; *rebinds > 1 {
		return field(itemPath(idx, "workflow_id"), CodeOneRebind, "Only one workflow rebind can run per request.")
	}
	c.Rebind = &rebind.Payload{TeamID: team, IssueTypeID: it.IssueTypeID, FromWorkflowID: c.Old.WorkflowID, ToWorkflowID: c.Row.WorkflowID,
		Mapping: it.StatusMapping}
	c.Row.WorkflowID = c.Old.WorkflowID
	return nil
}

func (s *Service) targets(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (map[uuid.UUID]bool, error) {
	list, err := s.d.Targets.Statuses(ctx, q, ws, wf)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, apperr.NotFound("workflow")
	}
	m := make(map[uuid.UUID]bool, len(list))
	for _, st := range list {
		m[st.ID] = true
	}
	return m, nil
}
