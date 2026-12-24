package fieldshttp

//authz:public the service asks field.definition.manage before its writes

import (
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type patchBody struct {
	ExpectedVersion *int              `json:"expected_version"`
	NameI18n        map[string]string `json:"name_i18n"`
	DescriptionI18n map[string]string `json:"description_i18n"`
	TypeConfig      json.RawMessage   `json:"type_config"`
	IsIndexed       *bool             `json:"is_indexed"`
	SortKey         *string           `json:"sort_key"`
}

// PatchField is PATCH /v1/fields/{id} (updateField): name, description, type_config; the type never changes here.
func PatchField(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var b patchBody
		if err = r.Bind(&b); err != nil {
			return nil, err
		}
		if b.ExpectedVersion == nil {
			return nil, requiredField("expected_version")
		}
		in := fields.PatchInput{ExpectedVersion: *b.ExpectedVersion, NameI18n: b.NameI18n, DescriptionI18n: b.DescriptionI18n, TypeConfig: b.TypeConfig, IsIndexed: b.IsIndexed, SortKey: b.SortKey}
		return d.write(r, func(tx db.Tx) (fields.Def, error) { return d.Svc.Patch(r.Context(), tx, r.Actor, id, in) })
	}
}
