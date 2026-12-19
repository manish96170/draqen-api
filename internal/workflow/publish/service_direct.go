package publish

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// DirectInput is a PATCH on a plan without draft_publish (RULE-57): the ops are applied to the live document and published in the same request.
type DirectInput struct {
	WorkflowID uuid.UUID
	Ops        []draft.Op
	By         uuid.UUID
	Actor      reqctx.Actor
}

// PatchDirect applies the ops to the live snapshot, validates and publishes in the caller's transaction, and keeps no draft (RULE-57). The atoms
// are the per-op atoms of patchWorkflowDraft; workflow.publish is not asked for because the plan below Plus does not have it, and a plan that has
// draft_publish is refused (ErrUseDraft: edit the shared draft and publish it, so the publish atom cannot be skipped). A validation error
// is returned as an error (422) and the caller's rollback leaves nothing changed; a moved base is 409. It refuses a workflow that holds an open
// draft (the shared draft is the one place edits go).
func (s *Service) PatchDirect(ctx context.Context, tx db.Tx, in DirectInput) (PublishResult, error) {
	if len(in.Ops) == 0 || len(in.Ops) > draft.MaxOps {
		return PublishResult{}, apperr.Validation(apperr.FieldError{Path: "/ops", Code: draft.CodeArgsInvalid, Message: "validation." + draft.CodeArgsInvalid})
	}
	if err := draft.Authorize(ctx, s.authz, in.Actor, in.Ops); err != nil {
		return PublishResult{}, err
	}
	ws, err := s.workspace(ctx)
	if err != nil {
		return PublishResult{}, err
	}
	if s.domain.Entitlements.Has(ctx, ws, s.domain.EntitlementKey()) {
		e := apperr.Conflict(nil)
		e.Cause = ErrUseDraft
		return PublishResult{}, e
	}
	raw, err := s.domain.Snapshot(ctx, tx, ws, Subject(in.WorkflowID))
	if err != nil {
		return PublishResult{}, err
	}
	doc, err := draft.Decode(raw)
	if err != nil {
		return PublishResult{}, err
	}
	env, err := s.env(ctx, tx, ws, in.WorkflowID)
	if err != nil {
		return PublishResult{}, err
	}
	next, err := draft.ApplyAll(doc, in.Ops, env)
	if err != nil {
		return PublishResult{}, directOpError(err)
	}
	out, err := draft.Encode(next)
	if err != nil {
		return PublishResult{}, err
	}
	v, err := s.eng.DirectPublish(ctx, tx, Subject(in.WorkflowID), out, in.By)
	if err != nil {
		return PublishResult{}, err
	}
	return PublishResult{Outcome: v.Outcome, Number: v.Number, VersionID: v.ID}, nil
}

func (s *Service) env(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (draft.Env, error) {
	pub, err := s.live.PublishedStatuses(ctx, q, ws, wf)
	if err != nil {
		return draft.Env{}, err
	}
	plans, err := s.live.CompletedPlans(ctx, q, ws, wf)
	if err != nil {
		return draft.Env{}, err
	}
	return draft.Env{NewID: s.newID, Published: pub, PlanOK: func(plan, st uuid.UUID) bool { return plans[plan] == st }}, nil
}

// directOpError reports an op rejection as validation_failed with the op index in the path, like Patch.
func directOpError(err error) error {
	var ie *draft.IndexedError
	var oe *draft.OpError
	if !errors.As(err, &ie) || !errors.As(ie.Err, &oe) {
		return err
	}
	return apperr.Validation(apperr.FieldError{Path: "/ops/" + itoa(ie.Index) + oe.Path, Code: oe.Code, Message: oe.Message})
}
