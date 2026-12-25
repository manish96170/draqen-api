package cycles

//authz:public the service authorizes cycle.complete on the team of the cycle after its reads (service_preview.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// PreviewCycleCompletion is GET /v1/cycles/{id}/complete-preview (previewCycleCompletion): a keyset page of the unfinished issues the caller may see, the
// target a rollover would use and the default action. Needs cycle.complete on the team. first is 1..250, default 100, capped by the workspace setting
// cycles.list_page_cap (400 first out_of_range above it).
func PreviewCycleCompletion(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		pg, err := r.Page()
		if err != nil {
			return nil, err
		}
		var p Preview
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			p, err = d.Svc.CompletePreview(ctx, tx, id, askedFirst(r, pg), pg.After)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: previewDTO(p)}, nil
	}
}
