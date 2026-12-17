package workflowhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// ProposeStatusMapping is GET /v1/workflows/{id}/status-mapping?to= (proposeStatusMapping): a target status for every live status of the
// workflow in the workflow to, by name and category. Needs workflow.read; an unknown workflow on either side is 404.
func ProposeStatusMapping(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		from, err := pathID(r)
		if err != nil {
			return nil, err
		}
		to, err := uuid.Parse(r.Query.Get("to"))
		if err != nil {
			return nil, invalidParam("to", "A valid workflow id is required.")
		}
		var pairs []rebind.Pair
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "workflow.read", authz.Scope{}, true); err != nil {
				return err
			}
			var err error
			pairs, err = d.Mapper.Propose(ctx, tx, r.Actor, from, to)
			return err
		})
		if errors.Is(err, rebind.ErrWorkflowNotFound) {
			return nil, apperr.NotFound("workflow")
		}
		if err != nil {
			return nil, err
		}
		if pairs == nil {
			pairs = []rebind.Pair{}
		}
		return &router.Response{Status: http.StatusOK, Body: map[string]any{"pairs": pairs}}, nil
	}
}
