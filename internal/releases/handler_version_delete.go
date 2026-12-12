package releases

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DeleteVersion is DELETE /v1/versions/{id} (deleteVersion): soft delete, links removed (RULE-27). Needs version.manage on the scope of the
// version. 409 release_published while a published release exists. The permission check runs in its own read-only transaction (a denial may
// write an audit row), the write transaction re-reads the row under its lock.
func DeleteVersion(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			v, err := d.Svc.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, atomVersionManage, scopeOfVersion(v), true)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			return d.Svc.Delete(ctx, tx, id)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusNoContent}, nil
	}
}
