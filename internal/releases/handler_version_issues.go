package releases

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// ListVersionIssues is GET /v1/versions/{id}/issues (listVersionIssues): the issues linked to the version with kind fix or affects, keyset by
// the issue sort key, under the viewer predicate of the caller (restricted issues never appear). Needs release.read on the version's scope.
func ListVersionIssues(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := idParam(r)
		if err != nil {
			return nil, err
		}
		in, err := issuesQuery(r, id)
		if err != nil {
			return nil, err
		}
		var pg Page[IssueRow]
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			v, err := d.Svc.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := d.Gate.Require(ctx, r.Actor, atomReleaseRead, scopeOfVersion(v), true); err != nil {
				return err
			}
			pg, err = d.Svc.ListIssues(ctx, tx, in)
			return err
		})
		if err != nil {
			return nil, mapErr(err)
		}
		return &router.Response{Status: http.StatusOK, Body: toIssuesPage(pg)}, nil
	}
}
