package fieldshttp

import (
	"context"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// GetIssueFieldConfig is GET /v1/issues/{id}/field-config (getIssueFieldConfig): the fields of the issue's team and type for the caller, with
// editable decided against the issue status category. Needs field.config.read on the issue's team; an issue the caller cannot see is 404.
func GetIssueFieldConfig(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var ref IssueRef
		var c caller
		err = d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			var err error
			if ref, err = d.Issues.Ref(ctx, tx, r.Actor, id); err != nil {
				return mapErr(err)
			}
			if err = d.Gate.Require(ctx, r.Actor, "field.config.read", authz.Scope{TeamID: ref.TeamID, IssueTypeID: ref.IssueTypeID}, true); err != nil {
				return err
			}
			c, err = d.Prepare(ctx, tx, r.Actor, ref.TeamID)
			return err
		})
		if err != nil {
			return nil, err
		}
		cfg, err := d.finish(ctx, r.Actor, c, ref.TeamID, &ref.IssueTypeID, &fieldcfg.IssueView{StatusCategory: ref.StatusCategory})
		if err != nil {
			return nil, err
		}
		return respond(r, cfg), nil
	}
}
