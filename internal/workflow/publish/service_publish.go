package publish

import (
	"context"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// MaxComment is the maxLength of the publish comment in the contract.
const MaxComment = 500

// Service is the exported publish, versions and restore service (F06-05). It enforces its own atoms: the HTTP layer adds nothing to them.
type Service struct {
	authz  authz.Authorizer
	eng    Engine
	store  Store
	domain *Domain
	live   draft.Live
	newID  func() uuid.UUID
}

// New needs every collaborator; the authorizer is mandatory (a nil one is an error, not an allow-all).
func New(a authz.Authorizer, e Engine, s Store, d *Domain, l draft.Live, newID func() uuid.UUID) (*Service, error) {
	if a == nil || e == nil || s == nil || d == nil || l == nil {
		return nil, ErrBadDeps
	}
	return &Service{authz: a, eng: e, store: s, domain: d, live: l, newID: newID}, nil
}

// PublishInput is the body of publishWorkflowDraft plus the target. ExpectedDraftVersion is required (a replay key).
type PublishInput struct {
	WorkflowID           uuid.UUID
	ExpectedDraftVersion int
	Comment              string
	By                   uuid.UUID
	Actor                reqctx.Actor
}

// PublishResult: Outcome "" is a published version; "conflicted" and "invalid" are answers, not errors, so the caller commits the status the engine
// wrote and then answers 409 or 422 (see config.Outcome). Replayed is true when the draft was already published by the call being repeated.
type PublishResult struct {
	Outcome    config.Outcome
	Validation config.Validation
	Number     int
	VersionID  uuid.UUID
	DraftID    uuid.UUID
	Replayed   bool
}

func (s *Service) workspace(ctx context.Context) (uuid.UUID, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Workspace == uuid.Nil {
		return uuid.Nil, ErrNoTx
	}
	return ti.Workspace, nil
}

// Publish publishes the open draft in the caller's transaction (RULE-56): lock, check expected_draft_version, then the engine validates, applies,
// inserts the version and bumps the epoch. A repeated call after success returns the same version (idempotent replay).
func (s *Service) Publish(ctx context.Context, tx db.Tx, in PublishInput) (PublishResult, error) {
	if err := s.authz.Require(ctx, in.Actor, "workflow.publish", authz.Scope{}, false); err != nil {
		return PublishResult{}, err
	}
	if utf8.RuneCountInString(in.Comment) > MaxComment {
		return PublishResult{}, apperr.Validation(apperr.FieldError{Path: "/comment", Code: "workflow.comment_too_long", Message: "validation.workflow.comment_too_long"})
	}
	ws, err := s.workspace(ctx)
	if err != nil {
		return PublishResult{}, err
	}
	if err := s.domain.Entitlements.Check(ctx, ws, s.domain.EntitlementKey()); err != nil {
		return PublishResult{}, err
	}
	if err := s.exists(ctx, tx, ws, in.WorkflowID); err != nil {
		return PublishResult{}, err
	}
	d, found, err := s.store.LockLatestDraft(ctx, tx, ws, in.WorkflowID)
	if err != nil {
		return PublishResult{}, err
	}
	if !found {
		return PublishResult{}, apperr.NotFound("draft")
	}
	if d.Status == "published" && in.ExpectedDraftVersion == d.Version-1 {
		return s.replay(d)
	}
	if in.ExpectedDraftVersion != d.Version {
		return PublishResult{}, staleDraft(d)
	}
	v, err := s.eng.Publish(ctx, tx, d.ID, in.Comment, in.By)
	if err != nil {
		return PublishResult{}, err
	}
	return PublishResult{Outcome: v.Outcome, Validation: v.Validation, Number: v.Number, VersionID: v.ID, DraftID: d.ID}, nil
}

func (s *Service) replay(d DraftRef) (PublishResult, error) {
	if d.Number == 0 {
		return PublishResult{}, ErrNoVersion
	}
	return PublishResult{Number: d.Number, VersionID: d.VersionID, DraftID: d.ID, Replayed: true}, nil
}

func (s *Service) exists(ctx context.Context, q db.Querier, ws, wf uuid.UUID) error {
	ok, err := s.store.Exists(ctx, q, ws, wf)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("workflow")
	}
	return nil
}

// staleDraft is the 409 of RULE-55: the caller's expected_draft_version is not the stored one.
func staleDraft(d DraftRef) error {
	e := apperr.Conflict(map[string]any{"version": d.Version, "draft_id": d.ID, "status": d.Status})
	e.Cause = config.ErrStaleVersion
	return e
}
