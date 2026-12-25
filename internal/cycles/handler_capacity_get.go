package cycles

//authz:public the service authorizes cycle.read on the team of the cycle after its reads (service_capacity.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetCycleCapacity is GET /v1/cycles/{id}/capacity (getCycleCapacity): the capacity rows of a cycle with the planned load of each member in the unit of
// the cycle, the effective capacity of RULE-17 and the over-capacity flag. Needs cycle.read on the team; a cycle of a team the caller cannot see, another
// workspace's id and an unknown id are all 404. Planned counts only the issues the caller may see.
func GetCycleCapacity(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		var l CapacityList
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			l, err = d.Svc.CapacityStatus(ctx, tx, id)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: capacityDTO(l)}, nil
	}
}
