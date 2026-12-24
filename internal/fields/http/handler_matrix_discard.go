package fieldshttp

//authz:public the service asks field.config.edit before its writes

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DiscardFieldConfigDraft is DELETE /v1/field-configs/draft.
func DiscardFieldConfigDraft(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		err := d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error { return d.Svc.Discard(ctx, tx, r.Actor) })
		if err != nil {
			return nil, err
		}
		return &router.Response{Status: http.StatusNoContent}, nil
	}
}
