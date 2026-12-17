package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

// RestoreWorkflow is POST /v1/workflows/{id}/restore (restoreWorkflow): brings an archived workflow back. Needs workflow.edit. The unique live
// name can refuse it (409). Restoring a live workflow answers it unchanged.
func RestoreWorkflow(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var v lifecycle.View
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "workflow.edit", authz.Scope{}, false); err != nil {
				return err
			}
			var err error
			v, err = d.Lifecycle.Restore(ctx, tx, r.Actor, id)
			return err
		})
		if err != nil {
			return nil, err
		}
		body, err := workflowOf(v)
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: body}, nil
	}
}
