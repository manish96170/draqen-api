package workflowhttp

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// patchDirect is the path below the draft_publish plan (RULE-57): validate and publish in this transaction, keep no draft.
func patchDirect(ctx context.Context, d Deps, tx db.Tx, r *router.Request, wf uuid.UUID, ops []draft.Op) (draftResult, error) {
	res, err := d.Publisher.PatchDirect(ctx, tx, publish.DirectInput{WorkflowID: wf, Ops: ops, By: r.Actor.UserID, Actor: r.Actor})
	if err != nil {
		return draftResult{}, err
	}
	return draftResult{Published: true, Version: res.Number}, nil
}
