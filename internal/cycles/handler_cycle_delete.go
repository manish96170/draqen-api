package cycles

//authz:public the service authorizes cycle.manage on the team of the cycle after its reads and before any write (service_delete.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DeleteCycle is DELETE /v1/cycles/{id} (deleteCycle): soft delete of a cycle that never started and holds no issues (RULE-5). Needs cycle.manage on
// the team of the cycle. 409 cycle_started or cycle_has_issues otherwise.
func DeleteCycle(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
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
