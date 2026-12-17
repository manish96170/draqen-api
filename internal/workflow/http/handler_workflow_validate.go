package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ValidateWorkflowDraft is POST /v1/workflows/{id}/validate (validateWorkflowDraft): the full validation of the open draft, stored on it.
// Needs workflow.edit; no open draft is 404. The result is the answer even when it has errors (200, ok false).
func ValidateWorkflowDraft(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var v config.Validation
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "workflow.edit", authz.Scope{}, false); err != nil {
				return err
			}
			var err error
			v, err = d.Lifecycle.Validate(ctx, tx, r.Actor, id)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: validationOf(v)}, nil
	}
}
