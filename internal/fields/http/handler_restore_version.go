package fieldshttp

//authz:public the service asks config.version.restore and field.config.publish before its writes

import (
	"context"
	"strconv"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// RestoreFieldConfigVersion is POST /v1/field-configs/versions/{number}/restore: opens the shared draft from an earlier snapshot.
func RestoreFieldConfigVersion(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		n, err := strconv.Atoi(r.Params["number"])
		if err != nil || n < 1 {
			return nil, apperr.Validation(apperr.FieldError{Path: "number", Code: "invalid", Message: "Not a version number."})
		}
		var res fieldcfg.DraftResult
		err = d.DB.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			var err error
			res, err = d.Svc.Restore(ctx, tx, r.Actor, n)
			return err
		})
		if err != nil {
			return nil, err
		}
		return okBody(map[string]any{"draft": res.Draft, "published": false}), nil
	}
}
