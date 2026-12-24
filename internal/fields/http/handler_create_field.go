package fieldshttp

//authz:public the service asks field.definition.manage (and role_field.manage for a role field) before its writes

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type createBody struct {
	Key             string               `json:"key"`
	Type            string               `json:"type"`
	EntityType      string               `json:"entity_type"`
	NameI18n        map[string]string    `json:"name_i18n"`
	DescriptionI18n map[string]string    `json:"description_i18n"`
	IsRoleField     bool                 `json:"is_role_field"`
	TypeConfig      json.RawMessage      `json:"type_config"`
	Options         []fields.OptionInput `json:"options"`
}

// CreateField is POST /v1/fields (createField). Built and tested but not mounted: the route is idempotent and the Idempotency-Key replay is not
// wired (IdemStoreBody, lane A), so its operation stays in the designed fragment.
func CreateField(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		var b createBody
		if err := r.Bind(&b); err != nil {
			return nil, err
		}
		in := fields.CreateInput(b)
		resp, err := d.write(r, func(tx db.Tx) (fields.Def, error) { return d.Svc.Create(r.Context(), tx, r.Actor, in) })
		if err == nil {
			resp.Status = http.StatusCreated
		}
		return resp, err
	}
}
