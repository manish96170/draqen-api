package workflowhttp

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// PublishWorkflowDraft is POST /v1/workflows/{id}/publish (publishWorkflowDraft): publishes the open draft at expected_draft_version. Needs
// workflow.publish; the entitlement draft_publish is the router's. 409 when the draft moved or its base is stale, 422 when validation fails.
// A repeat of a publish that went through answers the same version (replay). The conflicted and invalid outcomes write the draft status, so
// the transaction commits before they become errors.
func PublishWorkflowDraft(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b publishBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		if b.ExpectedDraftVersion == nil {
			return nil, requiredField("expected_draft_version")
		}
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, _ db.Tx) error {
			return d.Gate.Require(ctx, r.Actor, "workflow.publish", authz.Scope{}, false)
		})
		if err != nil {
			return nil, err
		}
		var res publish.PublishResult
		in := publish.PublishInput{WorkflowID: id, ExpectedDraftVersion: *b.ExpectedDraftVersion, Comment: b.Comment, By: r.Actor.UserID, Actor: r.Actor}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			res, err = d.Publisher.Publish(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, err
		}
		if err = outcomeError(res); err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: map[string]any{"version": res.Number, "published_version_id": res.VersionID}}, nil
	}
}
