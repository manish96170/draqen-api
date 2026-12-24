package fieldshttp

//authz:public the service reads first and asks field.config.read and field.definition.read once after its reads (lock order)

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetFieldConfigMatrix is GET /v1/field-configs (getFieldConfigMatrix): the folded cells of one scope with the open draft overlaid.
func GetFieldConfigMatrix(d MatrixDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		team, err := uuidQuery(r, "team_id")
		if err != nil {
			return nil, err
		}
		typ, err := uuidQuery(r, "issue_type_id")
		if err != nil {
			return nil, err
		}
		sc := fieldcfg.ScopeRef{Scope: r.Query.Get("scope"), Team: team, IssueType: typ}
		var out fieldcfg.Matrix
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			out, err = d.Svc.GetMatrix(ctx, tx, r.Actor, sc, r.Query.Get("group_key"), r.Query.Get("q"))
			return err
		})
		if err != nil {
			return nil, err
		}
		return okBody(out), nil
	}
}
