package cycles

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// UpdateCycle is PATCH /v1/cycles/{id} (updateCycle): name, description, dates (only while upcoming or current, RULE-4) and capacity unit (upcoming
// only). Needs cycle.manage on the team of the cycle. 409 with the stored row for a stale expected_version, 409 cycle_overlap for dates that meet another
// cycle, 400 for dates that break RULE-2 or RULE-4.
func UpdateCycle(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		in, err := readPatch(r)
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
		var res Result
		var sync func() int64
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			sync = syncReader(tx)
			res, err = d.Svc.Update(ctx, tx, id, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return result(http.StatusOK, res, sync()), nil
	}
}
