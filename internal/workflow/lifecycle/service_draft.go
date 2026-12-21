package lifecycle

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Discard closes the open draft of the workflow (config_draft.discarded). Needs workflow.edit; no open draft is 404.
func (s *Service) Discard(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) error {
	id, err := s.openDraft(ctx, tx, actor, wf)
	if err != nil {
		return err
	}
	return s.d.Config.Discard(ctx, tx, id, actor.UserID)
}

// Validate validates the open draft and stores the result on it (RULE-12). Needs workflow.edit; no open draft is 404.
func (s *Service) Validate(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (config.Validation, error) {
	id, err := s.openDraft(ctx, tx, actor, wf)
	if err != nil {
		return config.Validation{}, err
	}
	return s.d.Config.Validate(ctx, tx, id)
}

func (s *Service) openDraft(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (uuid.UUID, error) {
	if s.d.Config == nil {
		return uuid.Nil, ErrBadDeps
	}
	if err := s.d.Authz.Require(ctx, actor, "workflow.edit", authz.Scope{}, false); err != nil {
		return uuid.Nil, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return uuid.Nil, err
	}
	ok, err := s.d.Drafts.Exists(ctx, tx, ws, wf)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, apperr.NotFound("workflow")
	}
	d, found, err := s.d.Drafts.LockLatestDraft(ctx, tx, ws, wf)
	if err != nil {
		return uuid.Nil, err
	}
	if !found || (d.Status != "open" && d.Status != "conflicted") {
		return uuid.Nil, apperr.NotFound("draft")
	}
	return d.ID, nil
}

// ValidateDraft validates draft id and stores the result on it (used after a patch, in the same transaction). The caller has authorized.
func (s *Service) ValidateDraft(ctx context.Context, tx db.Tx, id uuid.UUID) (config.Validation, error) {
	if s.d.Config == nil {
		return config.Validation{}, ErrBadDeps
	}
	return s.d.Config.Validate(ctx, tx, id)
}
