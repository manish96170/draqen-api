package issueviews

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// DeleteViewMeDisplay is DELETE /v1/views/{id}/me-display (deleteViewMeDisplay): resets the caller's own override to the view's
// display. Needs view.read and me.prefs.edit. 204 whether or not an override existed; only the caller's own row is touched.
func DeleteViewMeDisplay(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		k, err := keyOf(r)
		if err != nil {
			return nil, err
		}
		// The checks run in their own read-only transaction: a denial may write an audit row (own transaction of the auditor), and the
		// lock order of data-model/02 3.1 puts domain rows before audit within one transaction. The write transaction revalidates the
		// view against the team authorized here.
		var team uuid.UUID
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			if team, err = d.Store.ViewTeam(ctx, tx, k); err != nil {
				return err
			}
			if err = d.Gate.Require(ctx, r.Actor, atomViewRead, authz.Scope{TeamID: team}, true); err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, atomPrefsEdit, authz.Scope{}, false)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			return d.Store.Reset(ctx, tx, k, team)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: statusNoContent}, nil
	}
}
