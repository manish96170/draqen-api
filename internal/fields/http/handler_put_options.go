package fieldshttp

//authz:public the service asks field.definition.manage before its writes

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type optionsBody struct {
	ExpectedVersion *int                 `json:"expected_version"`
	Options         []fields.OptionInput `json:"options"`
}

// PutOptions is PUT /v1/fields/{id}/options: replaces the option list keeping ids; omitted options are archived.
func PutOptions(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b optionsBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		if b.ExpectedVersion == nil || b.Options == nil {
			return nil, requiredField("expected_version and options")
		}
		return d.write(r, func(tx db.Tx) (fields.Def, error) {
			return d.Svc.PutOptions(r.Context(), tx, r.Actor, id, *b.ExpectedVersion, b.Options)
		})
	}
}
