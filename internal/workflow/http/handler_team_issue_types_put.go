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

type putBody struct {
	ExpectedVersion   *int                  `json:"expected_version"`
	DefaultWorkflowID *uuid.UUID            `json:"default_workflow_id"`
	Items             []teamtypes.ItemInput `json:"items"`
}

// PutTeamIssueTypes is PUT /v1/teams/{id}/issue-types (putTeamIssueTypes): replace-set of the bindings. Needs issue_type.enable and
// team.settings.workflow.edit on the team (mode all). 200 with the new view, or 202 with the rebind job when one issue type changes workflow;
// 409 on a stale expected_version, workflow.unmapped_issues without a complete status_mapping and rebind_in_progress.
func PutTeamIssueTypes(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		team, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b putBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		if b.ExpectedVersion == nil {
			return nil, requiredField("expected_version")
		}
		if err = d.Gate.Require(ctx, r.Actor, "issue_type.enable", authz.Scope{TeamID: team}, true); err != nil {
			return nil, err
		}
		if err = d.Gate.Require(ctx, r.Actor, "team.settings.workflow.edit", authz.Scope{TeamID: team}, false); err != nil {
			return nil, err
		}
		var res teamtypes.Result
		in := teamtypes.Input{ExpectedVersion: *b.ExpectedVersion, DefaultWorkflowID: b.DefaultWorkflowID, Items: b.Items}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			res, err = d.TeamTypes.Replace(ctx, tx, r.Actor, team, in)
			return err
		})
		if err != nil {
			return nil, err
		}
		if res.JobID != uuid.Nil {
			return &router.Response{Status: http.StatusAccepted, Body: map[string]any{"job_id": res.JobID}}, nil
		}
		return &router.Response{Status: http.StatusOK, Body: res.View}, nil
	}
}
