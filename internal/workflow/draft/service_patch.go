package draft

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrStaleVersion: expected_draft_version is not the stored editor version (RULE-55, 409 with the current draft).
var ErrStaleVersion = errors.New("draft: expected_draft_version is stale")

// Service applies op batches to the shared open draft of a workflow.
type Service struct {
	authz  authz.Authorizer
	drafts Drafts
	live   Live
	newID  func() uuid.UUID
}

func New(a authz.Authorizer, d Drafts, l Live, newID func() uuid.UUID) (*Service, error) {
	if a == nil || d == nil || l == nil {
		return nil, ErrBadDeps
	}
	return &Service{authz: a, drafts: d, live: l, newID: newID}, nil
}

// PatchInput is DraftPatch plus the target. ExpectedVersion 0 means "the current one": the optimistic lock of Save still guards the write.
type PatchInput struct {
	WorkflowID      uuid.UUID
	ExpectedVersion int
	Ops             []Op
	By              uuid.UUID
	Actor           reqctx.Actor
}

// Result is the saved draft and its decoded document.
type Result struct {
	Draft config.Draft
	Doc   Doc
}

// Patch opens (or creates) the draft, rejects a stale expected version with 409, applies every op in order and saves once. Any op error aborts
// the whole batch: nothing is saved (the caller rolls the transaction back). Op errors are validation_failed with the op index in the path.
func (s *Service) Patch(ctx context.Context, tx db.Tx, in PatchInput) (Result, error) {
	if len(in.Ops) == 0 || len(in.Ops) > MaxOps {
		return Result{}, apperr.Validation(apperr.FieldError{Path: "/ops", Code: CodeArgsInvalid, Message: fmt.Sprintf("1 to %d ops", MaxOps)})
	}
	if err := s.authorize(ctx, in.Actor, in.Ops); err != nil {
		return Result{}, err
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Workspace == uuid.Nil {
		return Result{}, config.ErrNoTxContext
	}
	dr, err := s.drafts.Open(ctx, tx, config.Subject{Domain: "workflow", ID: in.WorkflowID}, in.By)
	if err != nil {
		return Result{}, err
	}
	if in.ExpectedVersion != 0 && in.ExpectedVersion != dr.Version {
		return Result{}, conflictOf(dr)
	}
	doc, err := Decode(dr.Document)
	if err != nil {
		return Result{}, err
	}
	env, err := s.env(ctx, tx, ti.Workspace, in.WorkflowID)
	if err != nil {
		return Result{}, err
	}
	env.ReplayScope = dr.ID
	next, err := ApplyAll(doc, in.Ops, env)
	if err != nil {
		return Result{}, fieldError(err)
	}
	raw, err := Encode(next)
	if err != nil {
		return Result{}, err
	}
	saved, err := s.drafts.Save(ctx, tx, dr.ID, raw, dr.Version, in.By)
	if err != nil {
		return Result{}, err
	}
	return Result{Draft: saved, Doc: next}, nil
}

func (s *Service) env(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (Env, error) {
	pub, err := s.live.PublishedStatuses(ctx, q, ws, wf)
	if err != nil {
		return Env{}, err
	}
	plans, err := s.live.CompletedPlans(ctx, q, ws, wf)
	if err != nil {
		return Env{}, err
	}
	return Env{NewID: s.newID, Published: pub, PlanOK: func(plan, st uuid.UUID) bool { return plans[plan] == st }}, nil
}

func conflictOf(d config.Draft) error {
	e := apperr.Conflict(map[string]any{"version": d.Version, "draft_id": d.ID})
	e.Cause = ErrStaleVersion
	return e
}

func fieldError(err error) error {
	var ie *IndexedError
	var oe *OpError
	if !errors.As(err, &ie) || !errors.As(ie.Err, &oe) {
		return err
	}
	return apperr.Validation(apperr.FieldError{Path: "/ops/" + itoa(ie.Index) + oe.Path, Code: oe.Code, Message: oe.Message})
}
