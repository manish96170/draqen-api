package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// RestoreInput names the version to restore. Both atoms of the contract (mode all) are required.
type RestoreInput struct {
	WorkflowID uuid.UUID
	Number     int
	By         uuid.UUID
	Actor      reqctx.Actor
}

// Restore opens the shared draft from the snapshot of an earlier version (RULE-58); it publishes nothing and never touches issues. A snapshot
// that holds a status that cannot come back is 422 workflow.restore_deleted_status listing them, and no draft is left behind (the caller rolls
// back). The draft then meets the validation of the present on publish.
func (s *Service) Restore(ctx context.Context, tx db.Tx, in RestoreInput) (config.Draft, error) {
	if err := s.authz.Require(ctx, in.Actor, "config.version.restore", authz.Scope{}, false); err != nil {
		return config.Draft{}, err
	}
	if err := s.authz.Require(ctx, in.Actor, "workflow.publish", authz.Scope{}, false); err != nil {
		return config.Draft{}, err
	}
	ws, err := s.workspace(ctx)
	if err != nil {
		return config.Draft{}, err
	}
	if in.Number < 1 {
		return config.Draft{}, apperr.NotFound("config_version")
	}
	if err := s.exists(ctx, tx, ws, in.WorkflowID); err != nil {
		return config.Draft{}, err
	}
	d, err := s.eng.Restore(ctx, tx, Subject(in.WorkflowID), in.Number, in.By)
	if err != nil {
		return config.Draft{}, err
	}
	return d, s.checkRevivable(ctx, tx, ws, in.WorkflowID, d.Document)
}

// checkRevivable is the check of RULE-58 on the restored document.
func (s *Service) checkRevivable(ctx context.Context, tx db.Tx, ws, wf uuid.UUID, raw []byte) error {
	snap, err := draft.Decode(raw)
	if err != nil {
		return apperr.Validation(apperr.FieldError{Path: "/document", Code: CodeDocInvalid, Message: "validation." + CodeDocInvalid})
	}
	live, _, err := s.domain.live(ctx, tx, ws, wf)
	if err != nil {
		return err
	}
	rev, err := Classify(ctx, tx, s.store, ws, wf, live, snap)
	if err != nil {
		return err
	}
	if len(rev.Blocked) > 0 {
		return restoreError(rev.Blocked)
	}
	return nil
}
