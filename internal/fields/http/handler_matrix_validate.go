package fieldshttp

//authz:public the service asks field.config.edit after its reads

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ValidateFieldConfigDraft is POST /v1/field-configs/validate: validates the open draft (or the live rows) and writes nothing.
func ValidateFieldConfigDraft(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var rep fieldcfg.Report
		err := d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			rep, err = d.Svc.Validate(ctx, tx, r.Actor)
			return err
		})
		if err != nil {
			return nil, err
		}
		return okBody(validationBody(rep)), nil
	}
}
