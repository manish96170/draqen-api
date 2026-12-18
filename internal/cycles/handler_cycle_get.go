package cycles

//authz:public the service authorizes cycle.read on the team of the cycle after its reads (service_core.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetCycle is GET /v1/cycles/{id} (getCycle): one live cycle. Needs cycle.read on the team of the cycle; a cycle of a team the caller cannot see,
// another workspace's id and an unknown id are all 404.
func GetCycle(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		var c Cycle
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			c, err = d.Svc.Get(ctx, tx, id)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: ToDTO(c)}, nil
	}
}
