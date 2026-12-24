package fieldshttp

//authz:public the service asks field.usage.read after its reads

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetFieldUsage is GET /v1/fields/{id}/usage (getFieldUsage).
func GetFieldUsage(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var out any
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			out, err = d.Svc.Usage(ctx, tx, r.Actor, id)
			return err
		})
		if err != nil {
			return nil, err
		}
		return ok(out), nil
	}
}
