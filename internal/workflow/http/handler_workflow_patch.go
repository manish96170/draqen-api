package workflowhttp

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const entDraftPublish = "draft_publish"

// PatchWorkflowDraft is PATCH /v1/workflows/{id} (patchWorkflowDraft): applies typed ops to the open draft, which is created when absent. Needs
// workflow.edit; the atoms of the op classes (transitions, gates, SLA pauses) are checked by the services. Below the draft_publish plan the
// ops are validated and published in the same transaction and the answer has published true and no draft (RULE-57); a validation error
// leaves nothing changed.
func PatchWorkflowDraft(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b patchBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		ops, err := decodeOps(b.Ops)
		if err != nil {
			return nil, err
		}
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, _ db.Tx) error {
			return d.Gate.Require(ctx, r.Actor, "workflow.edit", authz.Scope{}, false)
		})
		if err != nil {
			return nil, err
		}
		var out draftResult
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			if d.Ent.Has(ctx, r.Actor.WorkspaceID, entDraftPublish) {
				out, err = patchDraft(ctx, d, tx, r, id, b, ops)
			} else {
				out, err = patchDirect(ctx, d, tx, r, id, ops)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusOK, Body: out}, nil
	}
}

func patchDraft(ctx context.Context, d Deps, tx db.Tx, r *router.Request, wf uuid.UUID, b patchBody, ops []draft.Op) (draftResult, error) {
	res, err := d.Drafts.Patch(ctx, tx, draft.PatchInput{WorkflowID: wf, ExpectedVersion: b.ExpectedDraftVersion, Ops: ops, By: r.Actor.UserID, Actor: r.Actor})
	if err != nil {
		return draftResult{}, err
	}
	out := draftResult{}
	if b.Validate == nil || *b.Validate {
		v, err := d.Lifecycle.ValidateDraft(ctx, tx, res.Draft.ID)
		if err != nil {
			return out, err
		}
		vo := validationOf(v)
		out.Validation = &vo
	}
	if out.Draft, err = draftOfConfig(wf, res.Draft, r.Actor.UserID, clock.From(ctx).Now().UTC()); err != nil {
		return out, err
	}
	return out, nil
}
