package fieldcfg

import (
	"context"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// PublishInput is publishFieldConfigDraft. The backfill strategies are removed by the trim list: a non-empty Backfills is refused.
type PublishInput struct {
	ExpectedDraftVersion int
	Comment              string
	Backfills            int
}

// PublishResult: Outcome "" is a published version; "conflicted" and "invalid" are answers the caller commits before answering 409 or 422.
type PublishResult struct {
	Outcome    config.Outcome
	Number     int
	Validation Report
	ConfigVal  config.Validation
	DraftID    uuid.UUID
}

// Publish publishes the open draft under the row lock (RULE-56): stale expected version is 409, the engine re-validates inside the transaction.
func (s *MatrixService) Publish(ctx context.Context, tx db.Tx, a reqctx.Actor, in PublishInput) (PublishResult, error) {
	if s.d.Engine == nil {
		return PublishResult{}, ErrNoEngine
	}
	if utf8.RuneCountInString(in.Comment) > MaxComment {
		return PublishResult{}, invalidAt("/comment", "too_long", "comment is at most 500 characters.")
	}
	if in.Backfills > 0 {
		return PublishResult{}, invalidAt("/backfills", "invalid", "Backfill strategies are not available.")
	}
	ws, err := wsOf(ctx, a)
	if err != nil {
		return PublishResult{}, err
	}
	if err = s.d.Entitlements.Check(ctx, ws, s.d.Domain.EntitlementKey()); err != nil {
		return PublishResult{}, err
	}
	if err = s.d.Authz.Require(ctx, a, AtomConfigPublish, authzScope, false); err != nil {
		return PublishResult{}, err
	}
	d, found, err := s.d.Domain.Store.LockDraft(ctx, tx, ws)
	if err != nil {
		return PublishResult{}, err
	}
	if !found {
		return PublishResult{}, apperr.NotFound("draft")
	}
	if in.ExpectedDraftVersion != d.Version {
		return PublishResult{}, staleDraft(d)
	}
	v, err := s.d.Engine.Publish(ctx, tx, d.ID, in.Comment, a.UserID)
	if err != nil {
		return PublishResult{}, err
	}
	return PublishResult{Outcome: v.Outcome, Number: v.Number, DraftID: d.ID, ConfigVal: v.Validation}, nil
}

// Discard is discardFieldConfigDraft.
func (s *MatrixService) Discard(ctx context.Context, tx db.Tx, a reqctx.Actor) error {
	if s.d.Engine == nil {
		return ErrNoEngine
	}
	ws, err := wsOf(ctx, a)
	if err != nil {
		return err
	}
	if err = s.d.Authz.Require(ctx, a, AtomConfigEdit, authzScope, false); err != nil {
		return err
	}
	d, found, err := s.d.Domain.Store.LockDraft(ctx, tx, ws)
	if err != nil {
		return err
	}
	if !found {
		return apperr.NotFound("draft")
	}
	return s.d.Engine.Discard(ctx, tx, d.ID, a.UserID)
}

// Restore is restoreFieldConfigVersion: opens the shared draft from the snapshot of an earlier version; publishes nothing, touches no issue.
// The snapshot is decoded strictly and meets the validation of the present on publish.
func (s *MatrixService) Restore(ctx context.Context, tx db.Tx, a reqctx.Actor, number int) (DraftResult, error) {
	if s.d.Engine == nil {
		return DraftResult{}, ErrNoEngine
	}
	ws, err := wsOf(ctx, a)
	if err != nil {
		return DraftResult{}, err
	}
	if number < 1 {
		return DraftResult{}, apperr.NotFound("config_version")
	}
	v, found, err := s.d.Domain.Store.Version(ctx, tx, ws, number)
	if err != nil {
		return DraftResult{}, err
	}
	if found {
		if _, err = DecodeDoc(v.Snapshot); err != nil {
			return DraftResult{}, err
		}
	}
	live, err := s.liveDoc(ctx, tx, ws)
	if err != nil {
		return DraftResult{}, err
	}
	if err = s.d.Authz.Require(ctx, a, "config.version.restore", authzScope, false); err != nil {
		return DraftResult{}, err
	}
	if err = s.d.Authz.Require(ctx, a, "field.config.publish", authzScope, false); err != nil {
		return DraftResult{}, err
	}
	if !found {
		return DraftResult{}, apperr.NotFound("config_version")
	}
	d, err := s.d.Engine.Restore(ctx, tx, subject(), number, a.UserID)
	if err != nil {
		return DraftResult{}, err
	}
	doc, err := DecodeDoc(d.Document)
	if err != nil {
		return DraftResult{}, err
	}
	return DraftResult{Draft: &DraftRef{ID: d.ID, Version: d.Version, ChangedCells: ChangedCells(live, doc)}}, nil
}
