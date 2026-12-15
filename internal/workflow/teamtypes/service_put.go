package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MaxItems bounds one replace-set (a workspace has far fewer issue types).
const MaxItems = 200

// Replace is putTeamIssueTypes: replace-set of the team bindings, immediate (D-F06-4). It needs issue_type.enable and team.settings.workflow.edit
// on the team (mode all) and runs in the caller's read-write transaction. Rows are never deleted: a row that is not listed is disabled.
// A change of workflow_id with issues needs status_mapping for every status that still holds issues (409 workflow.unmapped_issues otherwise);
// with the mapping complete the binding stays and the rebind job is queued (Result.JobID set, answer 202). The caller maps a version
// mismatch to 409 with the current view. The epoch is bumped first (lock-order step 1) and unconditionally: a request that changes nothing still
// costs one epoch, which only makes the engine caches reload.
func (s *Service) Replace(ctx context.Context, tx db.Tx, actor reqctx.Actor, team uuid.UUID, in Input) (Result, error) {
	if err := s.d.Authz.Require(ctx, actor, "issue_type.enable", authz.Scope{TeamID: team}, true); err != nil {
		return Result{}, err
	}
	if err := s.d.Authz.Require(ctx, actor, "team.settings.workflow.edit", authz.Scope{TeamID: team}, false); err != nil {
		return Result{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Result{}, err
	}
	if _, err = s.d.Bump.Bump(ctx, tx, ws); err != nil { // lock-order step 1 (the epoch row) comes before the team and binding rows
		return Result{}, err
	}
	cur, err := s.view(ctx, tx, ws, team, true)
	if err != nil {
		return Result{}, err
	}
	if in.ExpectedVersion != cur.Version {
		return Result{}, apperr.Conflict(cur)
	}
	if err = s.validate(ctx, tx, ws, in); err != nil {
		return Result{}, err
	}
	plan, err := s.plan(ctx, tx, ws, team, in)
	if err != nil {
		return Result{}, err
	}
	job, err := s.apply(ctx, tx, ws, team, in, plan)
	if err != nil {
		return Result{}, err
	}
	v, err := s.view(ctx, tx, ws, team, false)
	if err != nil {
		return Result{}, err
	}
	// Events last: the audit row is written at stage time and lock order 02 3.1 allows no domain statement after it.
	return Result{View: v, JobID: job}, s.emitAll(ctx, tx, team, plan)
}

func (s *Service) validate(ctx context.Context, q db.Querier, ws uuid.UUID, in Input) error {
	if len(in.Items) > MaxItems {
		return field("items", "too_many_items", "Too many items.")
	}
	seen := map[uuid.UUID]bool{}
	var types, wfs []uuid.UUID
	for i, it := range in.Items {
		if seen[it.IssueTypeID] {
			return field(itemPath(i, "issue_type_id"), "duplicate", "The issue type is listed twice.")
		}
		seen[it.IssueTypeID] = true
		if it.Position < 0 {
			return field(itemPath(i, "position"), "out_of_range", "The position must not be negative.")
		}
		types, wfs = append(types, it.IssueTypeID), append(wfs, it.WorkflowID)
	}
	if in.DefaultWorkflowID != nil {
		wfs = append(wfs, *in.DefaultWorkflowID)
	}
	bad, err := s.d.Store.MissingTypes(ctx, q, ws, types)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return field("items.issue_type_id", "unknown_reference", "The issue type does not exist in this workspace.")
	}
	if bad, err = s.d.Store.MissingWorkflows(ctx, q, ws, wfs); err != nil {
		return err
	}
	if len(bad) > 0 {
		return field("items.workflow_id", "unknown_reference", "The workflow does not exist in this workspace.")
	}
	return nil
}

func itemPath(i int, name string) string {
	return "items[" + itoa(i) + "]." + name
}
