package cycles

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// CreateCycle is POST /v1/cycles (createCycle): the next numbered cycle of a team. Needs cycle.manage on the team. 409 cycles_disabled when the team
// has cycles off, 409 cycle_overlap (extensions.conflicting_cycle_id) when the cycle or its cooldown meets another cycle of the team, 400 for dates
// that break RULE-2. The permission check runs in its own read-only transaction (a denial may write an audit row); the write transaction asks again.
func CreateCycle(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		in, err := readCreate(r)
		if err != nil {
			return nil, err
		}
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			return d.Gate.Require(ctx, r.Actor, "cycle.manage", teamScope(in.TeamID), false)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		var res Result
		var sync func() int64
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			sync = syncReader(tx)
			res, err = d.Svc.Create(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return result(http.StatusCreated, res, sync()), nil
	}
}
