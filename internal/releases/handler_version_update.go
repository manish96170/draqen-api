package releases

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// UpdateVersion is PATCH /v1/versions/{id} (updateVersion): rename, dates, order and state in one body. The atom depends on the fields sent
// (contract note): version.manage for name, description, dates and order; release.manage for state and move_unresolved_to. Both are required
// when the body carries both kinds. A state change follows RULE-24 (422 invalid_state_transition otherwise).
func UpdateVersion(d Deps) router.Handler {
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
			v, err := d.Svc.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			for _, atom := range atomsFor(in) {
				if err := d.Gate.Require(ctx, r.Actor, atom, scopeOfVersion(v), atom == atomVersionManage); err != nil {
					return err
				}
			}
			return nil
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
