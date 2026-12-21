package workflowhttp

import (
	"context"
	"net/http"
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// RestoreWorkflowVersion is POST /v1/workflows/{id}/versions/{number}/restore (restoreWorkflowVersion): opens the shared draft from the
// snapshot of an earlier version; nothing is published (RULE-58). Needs config.version.restore and workflow.publish. 409 when a draft is
// already open, 422 when the snapshot holds a status that cannot come back.
func RestoreWorkflowVersion(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(r.Params["number"])
		if err != nil || n < 1 {
			return nil, apperr.NotFound("config_version")
		}
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, _ db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, "config.version.restore", authz.Scope{}, false); err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, "workflow.publish", authz.Scope{}, false)
		})
		if err != nil {
			return nil, err
		}
		var dr config.Draft
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			dr, err = d.Publisher.Restore(ctx, tx, publish.RestoreInput{WorkflowID: id, Number: n, By: r.Actor.UserID, Actor: r.Actor})
			return err
		})
		if err != nil {
			return nil, err
		}
		out, err := draftOfConfig(id, dr, r.Actor.UserID, clock.From(ctx).Now().UTC())
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: draftResult{Draft: out}}, nil
	}
}
