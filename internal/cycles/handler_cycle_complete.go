package cycles

//authz:public the service authorizes cycle.complete on the team of the cycle after its reads and before any write (service_complete.go); one audit-writing denial point keeps the lock order

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// CompleteCycle is POST /v1/cycles/{id}/complete (completeCycle): 200 when at most 200 issues are unfinished, 202 with the rollover job above that.
// Needs cycle.complete on the team. 409 conflict when the cycle is already completed (also the second of two concurrent clicks), 422 for an unknown
// action or target. Designed, not mounted, until the issues module offers the IssueMover (F04 BatchSetCycle).
func CompleteCycle(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		in, err := readComplete(r)
		if err != nil {
			return nil, err
		}
		var res CompleteResult
		var sync func() int64
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			sync = syncReader(tx)
			res, err = d.Svc.Complete(ctx, tx, id, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		status := http.StatusOK
		if res.Job != nil {
			status = http.StatusAccepted
		}
		return &router.Response{Status: status, Body: completeDTO(res, sync())}, nil
	}
}
