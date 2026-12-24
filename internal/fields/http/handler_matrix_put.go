package fieldshttp

//authz:public the service asks field.config.edit after its reads and before its writes

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type cellsBody struct {
	ExpectedDraftVersion int                  `json:"expected_draft_version"`
	Scope                *fieldcfg.ScopeRef   `json:"scope"`
	Cells                []fieldcfg.CellPatch `json:"cells"`
}

// PutFieldConfigCells is PUT /v1/field-configs (putFieldConfigCells): edits cells of the shared draft at one scope; below the draft_publish plan
// the cells are validated and published in the same request.
func PutFieldConfigCells(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var b cellsBody
		if err := r.Bind(&b); err != nil {
			return nil, err
		}
		if b.Scope == nil || b.Cells == nil {
			return nil, requiredField("scope and cells")
		}
		var res fieldcfg.DraftResult
		err := d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			res, err = d.Svc.PutCells(ctx, tx, r.Actor, fieldcfg.CellsInput{ExpectedDraftVersion: b.ExpectedDraftVersion, Scope: *b.Scope, Cells: b.Cells})
			return err
		})
		if err != nil {
			return nil, err
		}
		return okBody(map[string]any{"draft": res.Draft, "published": res.Published, "validation": validationBody(res.Validation)}), nil
	}
}
