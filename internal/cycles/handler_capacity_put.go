package cycles

//authz:public the service authorizes cycle.capacity.edit on the team of the cycle after its reads and before any write (service_capacity_put.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// PutCycleCapacity is PUT /v1/cycles/{id}/capacity (putCycleCapacity): upserts up to 200 capacity rows, all or nothing, and answers the status list.
// Needs cycle.capacity.edit on the team; a holder under own_only may send exactly their own row, any other row denies the whole request (403, nothing is
// written, RULE-18). 409 capacity_disabled while cycles.capacity_enabled is off, 400 for a bad row, a member outside the team is a validation problem.
func PutCycleCapacity(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		in, err := readCapacity(r)
		if err != nil {
			return nil, err
		}
		var res CapacityResult
		var sync func() int64
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			sync = syncReader(tx)
			res, err = d.Svc.PutCapacity(ctx, tx, id, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		resp := &router.Response{Status: http.StatusOK, Body: capacityDTO(res.List), Headers: http.Header{}}
		if n := sync(); n > 0 {
			resp.Headers.Set("Draqen-Sync-Id", strconv.FormatInt(n, 10))
		}
		return resp, nil
	}
}
