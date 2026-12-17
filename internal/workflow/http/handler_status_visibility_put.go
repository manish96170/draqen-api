package workflowhttp

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

type visBody struct {
	TeamID    uuid.UUID             `json:"team_id"`
	HiddenFor []teamtypes.HiddenFor `json:"hidden_for"`
}

// PutStatusVisibility is PUT /v1/statuses/{id}/visibility (putStatusVisibility): replaces the subjects the status is hidden from in the
// team, immediately. Needs workflow.status.visibility.manage on the team; the entitlement workflow_custom is the router's.
func PutStatusVisibility(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		status, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b visBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		if b.TeamID == uuid.Nil || b.HiddenFor == nil {
			return nil, requiredField("team_id and hidden_for")
		}
		if err = d.Gate.Require(ctx, r.Actor, "workflow.status.visibility.manage", authz.Scope{TeamID: b.TeamID}, true); err != nil {
			return nil, err
		}
		var v teamtypes.HiddenView
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			v, err = d.Visibility.Replace(ctx, tx, r.Actor, b.TeamID, status, b.HiddenFor)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: v}, nil
	}
}
