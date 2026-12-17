package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

// GetWorkflow is GET /v1/workflows/{id} (getWorkflow): the workflow with its usage and live document; ?include=draft adds the open draft. Needs
// workflow.read; a missing workflow is 404.
func GetWorkflow(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		inc := r.Query.Get("include")
		if inc != "" && inc != "draft" {
			return nil, invalidParam("include", "Only draft is supported.")
		}
		var v lifecycle.View
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "workflow.read", authz.Scope{}, true); err != nil {
				return err
			}
			var err error
			v, err = d.Lifecycle.Get(ctx, tx, r.Actor, id, inc == "draft")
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
