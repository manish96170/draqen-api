package issueviews

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetViewMeDisplay is GET /v1/views/{id}/me-display (getViewMeDisplay): the caller's own override of the view, or an empty one
// (version 0) when none is stored. Needs view.read on the view's team (an invisible view is 404) and me.prefs.edit.
func GetViewMeDisplay(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		k, err := keyOf(r)
		if err != nil {
			return nil, err
		}
		var st State
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			team, err := d.Store.ViewTeam(ctx, tx, k)
			if err != nil {
				return err
			}
			if err := d.Gate.Require(ctx, r.Actor, atomViewRead, authz.Scope{TeamID: team}, true); err != nil {
				return err
			}
			if err := d.Gate.Require(ctx, r.Actor, atomPrefsEdit, authz.Scope{}, false); err != nil {
				return err
			}
			st, err = d.Store.Read(ctx, tx, k)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: st}, nil
	}
}
