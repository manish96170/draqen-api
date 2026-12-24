package fieldshttp

//authz:public the service asks field.config.publish before taking the draft lock

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type publishBody struct {
	ExpectedDraftVersion *int             `json:"expected_draft_version"`
	Comment              string           `json:"comment"`
	Backfills            []map[string]any `json:"backfills"`
}

// PublishFieldConfigDraft is POST /v1/field-configs/publish. A rejected document or a moved base writes the status of the draft, so the
// transaction commits before the 422 or 409 is answered.
func PublishFieldConfigDraft(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var b publishBody
		if err := r.Bind(&b); err != nil {
			return nil, err
		}
		if b.ExpectedDraftVersion == nil {
			return nil, requiredField("expected_draft_version")
		}
		var res fieldcfg.PublishResult
		err := d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			res, err = d.Svc.Publish(ctx, tx, r.Actor, fieldcfg.PublishInput{ExpectedDraftVersion: *b.ExpectedDraftVersion, Comment: b.Comment, Backfills: len(b.Backfills)})
			return err
		})
		if err != nil {
			return nil, err
		}
		switch res.Outcome {
		case config.OutcomePublished:
			return &router.Response{Status: http.StatusOK, Body: map[string]any{"version": res.Number, "diff_summary": map[string]any{}}}, nil
		case config.OutcomeInvalid:
			f := make([]apperr.FieldError, 0, len(res.ConfigVal.Errors))
			for _, i := range res.ConfigVal.Errors {
				f = append(f, apperr.FieldError{Path: i.Path, Code: i.Code, Message: i.Code})
			}
			e := apperr.Validation(f...)
			e.Status = http.StatusUnprocessableEntity
			return nil, e
		}
		e := apperr.Conflict(map[string]any{"draft_id": res.DraftID, "status": "conflicted"})
		e.Cause = config.ErrBaseConflict
		return nil, e
	}
}
