package releases

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetPlanningVersion is GET /v1/versions/{id} (getPlanningVersion): one live version. Needs version.read on the scope of the version; a version
// of an invisible team, another workspace's id and an unknown id are all 404.
func GetPlanningVersion(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		var v Version
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			if v, err = d.Svc.Get(ctx, tx, id); err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, atomVersionRead, scopeOfVersion(v), true)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: ToDTO(v)}, nil
	}
}
