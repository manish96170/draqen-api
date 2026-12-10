package issueviews

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type putBody struct {
	Display         json.RawMessage `json:"display"`
	CollapsedGroups []string        `json:"collapsed_groups"`
	ExpectedVersion *int            `json:"expected_version"`
}

// PutViewMeDisplay is PUT /v1/views/{id}/me-display (putViewMeDisplay): replaces the caller's own override. Needs view.read and
// me.prefs.edit. expected_version: absent replaces, 0 creates only when none exists, n needs the stored version n; a mismatch is 409
// with the stored state in extensions.current. Unknown keys and out-of-range values are 422-class validation problems.
func PutViewMeDisplay(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		k, err := keyOf(r)
		if err != nil {
			return nil, err
		}
		in, err := readPut(r)
		if err != nil {
			return nil, err
		}
		var st State
		// The checks run in their own read-only transaction: a denial may write an audit row (own transaction of the auditor), and the
		// lock order of data-model/02 3.1 puts domain rows before audit within one transaction.
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			team, err := d.Store.ViewTeam(ctx, tx, k)
			if err != nil {
				return err
			}
			if err := d.Gate.Require(ctx, r.Actor, atomViewRead, authz.Scope{TeamID: team}, true); err != nil {
				return err
			}
			return d.Gate.Require(ctx, r.Actor, atomPrefsEdit, authz.Scope{}, false)
		})
		if err != nil {
			return nil, mapErr(err)
		}
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			st, err = d.Store.Replace(ctx, tx, k, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: st}, nil
	}
}

func readPut(r *router.Request) (PutInput, error) {
	var b putBody
	if err := r.Bind(&b); err != nil {
		return PutInput{}, err
	}
	exp, err := r.ExpectedVersion()
	if err != nil {
		return PutInput{}, err
	}
	if len(b.Display) == 0 {
		return PutInput{}, apperr.Validation(apperr.FieldError{Path: "display", Code: "required", Message: "Required."})
	}
	disp, err := ParseDisplay(b.Display, "display")
	if err != nil {
		return PutInput{}, err
	}
	if err := CheckCollapsed(b.CollapsedGroups); err != nil {
		return PutInput{}, err
	}
	return PutInput{Display: disp, CollapsedGroups: b.CollapsedGroups, Expected: exp}, nil
}
