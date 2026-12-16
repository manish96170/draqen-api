package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

// GetTeamIssueTypes is GET /v1/teams/{id}/issue-types (getTeamIssueTypes): the bindings of the team. Needs workflow.read on the team.
func GetTeamIssueTypes(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		team, err := pathID(r)
		if err != nil {
			return nil, err
		}
		if err = d.Gate.Require(ctx, r.Actor, "workflow.read", authz.Scope{TeamID: team}, true); err != nil {
			return nil, err
		}
		var v teamtypes.View
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			v, err = d.TeamTypes.Read(ctx, tx, r.Actor, team)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: v}, nil
	}
}
