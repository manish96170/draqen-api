package fieldshttp

//authz:public the service asks field.definition.manage before its writes

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ArchiveField is POST /v1/fields/{id}/archive; 409 field_locked while a job holds the field.
func ArchiveField(d DefDeps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return d.write(r, func(tx db.Tx) (fields.Def, error) { return d.Svc.Archive(r.Context(), tx, r.Actor, id) })
	}
}
