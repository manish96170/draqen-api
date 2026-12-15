package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// GetStatusVisibility is GET /v1/statuses/{id}/visibility?team_id= (getStatusVisibility): the subjects the status is hidden from in the team.
// Needs workflow.read on the team and an internal caller (customers and guests get 404: the rows name roles and groups).
func GetStatusVisibility(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		status, err := pathID(r)
		if err != nil {
			return nil, err
		}
		team, err := queryTeam(r)
		if err != nil {
			return nil, err
		}
		if err = d.Gate.Require(ctx, r.Actor, "workflow.read", authz.Scope{TeamID: team}, true); err != nil {
			return nil, err
		}
		var v teamtypes.HiddenView
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			v, err = d.Visibility.Read(ctx, tx, r.Actor, team, status)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: v}, nil
	}
}
