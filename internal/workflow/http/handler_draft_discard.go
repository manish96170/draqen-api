package workflowhttp

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DiscardWorkflowDraft is DELETE /v1/workflows/{id}/draft (discardWorkflowDraft): closes the open draft (config_draft.discarded). Needs
// workflow.edit; no open draft is 404.
func DiscardWorkflowDraft(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "workflow.edit", authz.Scope{}, false); err != nil {
				return err
			}
			return d.Lifecycle.Discard(ctx, tx, r.Actor, id)
		})
		if err != nil {
			return nil, err
		}
		return router.NoContent(), nil
	}
}
