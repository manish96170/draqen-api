package cycles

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
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			c, err := d.Svc.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, "cycle.manage", teamScope(c.TeamID), true)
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
