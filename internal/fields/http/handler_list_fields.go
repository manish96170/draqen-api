package fieldshttp

//authz:public the service reads first and asks field.definition.read once after its reads (lock order); a denied caller never gets a row

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListFields is GET /v1/fields (listFields): built-in, custom and role fields in sealed keyset pages; 503 without a cursor key.
func ListFields(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		pg, err := r.Page()
		if err != nil {
			return nil, err
		}
		in := fields.ListQuery{Kind: r.Query.Get("kind"), EntityType: r.Query.Get("entity_type"), IncludeArchived: r.Query.Get("include_archived") == "true", First: *pg.First, After: pg.After}
		var out fields.Page
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			out, err = d.Svc.List(ctx, tx, r.Actor, in)
			return err
		})
		if err != nil {
			return nil, err
		}
		return ok(out), nil
	}
}
