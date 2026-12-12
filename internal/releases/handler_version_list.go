package releases

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListVersions is GET /v1/versions (listVersions): keyset pages by (sort_key, id), filtered by team, project, state and name. Needs version.read
// on the scope named by team_id or project_id (the workspace scope without one); the service hides versions of private teams from non-members.
func ListVersions(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		in, err := listQuery(r)
		if err != nil {
			return nil, err
		}
		sc := authz.Scope{}
		if in.TeamID != nil {
			sc.TeamID = *in.TeamID
		}
		if in.ProjectID != nil {
			sc.ProjectID = *in.ProjectID
		}
		var pg Page[Version]
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			if err := d.Gate.Require(ctx, r.Actor, atomVersionRead, sc, true); err != nil {
				return err
			}
			var err error
			pg, err = d.Svc.List(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: pageDTO(pg)}, nil
	}
}
